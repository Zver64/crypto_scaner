import type Decimal from "decimal.js";

import {
	assertSupportedGridValue,
	extremes,
	GridDecimal,
	gridLevels,
	parseGridInput,
} from "@/features/instrument-analysis/grid-estimator/calculator/grid";
import {
	coinmGridMargin,
	usdmGridMargin,
} from "@/features/instrument-analysis/grid-estimator/calculator/minimum-investment";
import type {
	GridInput,
	GridType,
	PositionDirection,
} from "@/features/instrument-analysis/grid-estimator/calculator/types";

// A common futures maker fee; grid orders are limit orders.
const FUTURES_GRID_FEE_RATE = new GridDecimal("0.0002");

/**
 * The highest leverage the calculator accepts for a grid direction, up to the
 * contract's own maximum when it is known.
 */
export function futuresGridMaxLeverage(
	direction: PositionDirection,
	contractMaxLeverage: number | null,
): number {
	const gridMaximum = direction === "neutral" ? 40 : 20;
	return Math.min(gridMaximum, contractMaxLeverage ?? gridMaximum);
}

// Linear contracts are margined and settled in the quote currency; inverse
// contracts have a fixed USD notional and are margined and settled in the coin.
export type FuturesContract = "linear" | "inverse";

export interface FuturesGridInput extends GridInput {
	contract: FuturesContract;
	// The price the bot starts at; long and short grids fill the orders on its
	// far side at market.
	currentPrice: number;
	direction: PositionDirection;
	gridType: GridType;
	leverage: number;
	// The quantity step of an order: in coins for linear contracts, or the
	// contract value in USD for inverse ones. Null leaves quantities unrounded.
	lot: Decimal | null;
	// The rate of the contract's first leverage bracket; null leaves the
	// liquidation prices unknown.
	maintenanceMarginRate: Decimal | null;
	// The contract's own maximum leverage; null when it is unknown.
	maxLeverage: number | null;
}

// Amounts are in the margin currency: the quote for linear contracts, the
// coin for inverse ones.
interface FuturesGridTrade {
	grossProfit: Decimal;
	profit: Decimal;
	profitPercent: Decimal;
	// The price step of the trade relative to its lower price, in percent.
	stepPercent: Decimal;
}

// The side of a position or a trade; a neutral grid holds both.
export type PositionSide = Exclude<PositionDirection, "neutral">;

export interface FuturesGridLiquidation {
	// Null when the side can never be liquidated.
	price: Decimal | null;
	side: PositionSide;
}

export interface FuturesGridEstimate {
	// The liquidation of each side the grid holds: long, short, or long then
	// short for a neutral grid. Null without a maintenance margin rate.
	liquidations: FuturesGridLiquidation[] | null;
	lowerPrice: Decimal;
	// The quantity of every order: coins for linear contracts, USD for inverse
	// ones.
	orderQuantity: Decimal;
	stepPercentMaximum: Decimal;
	stepPercentMinimum: Decimal;
	tradeMaximum: FuturesGridTrade;
	tradeMinimum: FuturesGridTrade;
	upperPrice: Decimal;
}

// Net result of one grid trade relative to its opening order in the margin
// currency: a long buys at `lower` and sells at `upper`, a short sells at
// `upper` and buys back at `lower`. Fees are charged on the notional of both
// legs. A linear order opens `allocation` quote; an inverse order opens
// `allocation / openPrice` coin and gains `allocation × (1/lower − 1/upper)`.
function gridTrade(
	lower: Decimal,
	upper: Decimal,
	direction: PositionSide,
	contract: FuturesContract,
	allocation: Decimal,
): FuturesGridTrade {
	const openPrice = direction === "long" ? lower : upper;
	const closePrice = direction === "long" ? upper : lower;
	const isLinear = contract === "linear";
	const grossReturn = upper.minus(lower).div(isLinear ? openPrice : closePrice);
	// Fees per margin unit of the opening order: the closing leg's notional in
	// the margin currency, relative to the opening leg's.
	const closeLegShare = isLinear
		? closePrice.div(openPrice)
		: openPrice.div(closePrice);
	const netReturn = grossReturn.minus(
		FUTURES_GRID_FEE_RATE.times(new GridDecimal(1).plus(closeLegShare)),
	);
	const openAmount = isLinear ? allocation : allocation.div(openPrice);
	const profit = openAmount.times(netReturn);
	assertSupportedGridValue(profit, "Trade profit");
	return {
		grossProfit: openAmount.times(grossReturn),
		profit,
		profitPercent: netReturn.times(100),
		stepPercent: upper.minus(lower).div(lower).times(100),
	};
}

// Returns the price at which the margin balance equals the
// maintenance margin, or null when the position can never be liquidated.
// `quantity` is the position size in coins, `notional` its entry value in the
// quote, and `margin` is in the quote for linear and in the coin for inverse
// contracts.
function liquidationPriceOf(
	contract: FuturesContract,
	isLong: boolean,
	quantity: Decimal,
	notional: Decimal,
	margin: Decimal,
	mmr: Decimal,
): Decimal | null {
	const one = new GridDecimal(1);
	let price: Decimal;
	if (contract === "linear") {
		// WB ± Q·(LP − EP) = MMR·Q·LP.
		price = isLong
			? notional.minus(margin).div(quantity.times(one.minus(mmr)))
			: notional.plus(margin).div(quantity.times(one.plus(mmr)));
	} else {
		// In coins, with N the notional: WB ± (Q − N/LP) = MMR·N/LP.
		const denominator = isLong ? margin.plus(quantity) : quantity.minus(margin);
		if (!denominator.gt(0)) return null;
		price = notional
			.times(isLong ? one.plus(mmr) : one.minus(mmr))
			.div(denominator);
	}
	assertSupportedGridValue(price, "Liquidation price");
	return price.gt(0) ? price : null;
}

// Checks a futures grid's input and sizes its orders the way Binance does:
// every order holds the investment over the margin one unit of it needs
// (coins for linear contracts, USD for inverse ones), rounded down to the lot.
// The quantity is zero when the investment is below one lot an order.
function sizeFuturesGrid(input: FuturesGridInput) {
	const { gridCount, investment, lowerPrice, upperPrice } =
		parseGridInput(input);
	if (!Number.isFinite(input.currentPrice) || input.currentPrice <= 0) {
		throw new RangeError("Current price must be a positive number");
	}
	const maxLeverage = futuresGridMaxLeverage(
		input.direction,
		input.maxLeverage,
	);
	if (
		!Number.isFinite(input.leverage) ||
		input.leverage < 1 ||
		input.leverage > maxLeverage
	) {
		throw new RangeError(`Leverage must be from 1 to ${maxLeverage}`);
	}
	const currentPrice = new GridDecimal(input.currentPrice);
	const levels = gridLevels(lowerPrice, upperPrice, gridCount, input.gridType);
	const position = {
		direction: input.direction,
		leverage: input.leverage,
		price: currentPrice,
	};
	const one = new GridDecimal(1);
	const unitMargin =
		input.contract === "linear"
			? usdmGridMargin(levels, position, one)
			: coinmGridMargin(levels, position, one);
	const exactQuantity = investment.div(unitMargin);
	// Coins of each order for linear contracts, USD for inverse ones.
	const quantity = input.lot
		? exactQuantity.toNearest(input.lot, GridDecimal.ROUND_DOWN)
		: exactQuantity;
	return {
		currentPrice,
		investment,
		levels,
		lowerPrice,
		quantity,
		upperPrice,
	};
}

/**
 * The grid counts nearest to a grid's own that spend the investment fully:
 * the last counts before the order quantity drops a lot. Null when there is
 * none on that side.
 */
export interface FuturesGridCountFits {
	// Whether the grid's own count is one of them.
	isFit: boolean;
	next: number | null;
	previous: number | null;
}

/**
 * Returns the grid counts from `min` to `max` nearest to the input's, below
 * and above it, after which the order quantity drops a lot. The quantity falls
 * as the grid count grows, so each is found by binary search. An investment
 * too small for one lot per order fits only the largest count below that
 * still sizes. Null without a lot or outside `min` to `max`.
 */
export function futuresGridCountFits(
	input: FuturesGridInput,
	min: number,
	max: number,
): FuturesGridCountFits | null {
	if (!input.lot) return null;
	const quantityAt = (gridCount: number) => {
		try {
			return sizeFuturesGrid({ ...input, gridCount: String(gridCount) })
				.quantity;
		} catch {
			return new GridDecimal(0);
		}
	};
	const count = Number(input.gridCount);
	if (count < min || count > max) return null;
	const quantity = quantityAt(count);
	// The largest count from `low` to `high` whose quantity reaches `target`,
	// or null when none does.
	const lastReaching = (low: number, high: number, target: Decimal) => {
		let found: number | null = null;
		while (low <= high) {
			const middle = Math.floor((low + high) / 2);
			if (quantityAt(middle).gte(target)) {
				found = middle;
				low = middle + 1;
			} else {
				high = middle - 1;
			}
		}
		return found;
	};
	if (!quantity.gt(0)) {
		return {
			isFit: false,
			next: null,
			previous: lastReaching(min, count - 1, input.lot),
		};
	}
	// The end of the input's own quantity, unless the input is that end, then
	// the end of the next lower quantity.
	const end = lastReaching(count + 1, max, quantity);
	const nextQuantity = quantityAt(count + 1);
	return {
		isFit: end === null,
		next:
			end ??
			(count < max && nextQuantity.gt(0)
				? lastReaching(count + 1, max, nextQuantity)
				: null),
		previous: lastReaching(min, count - 1, quantity.plus(input.lot)),
	};
}

/**
 * Estimates a futures grid the way Binance sizes and checks it (see
 * `sizeFuturesGrid`). Orders sit on every level but the one nearest the
 * current price. A long or short grid fills those on the far side of the price
 * at market when the bot starts; a neutral grid fills nothing and buys below
 * the price and sells above it. A side's liquidation price is where the
 * position it fills order by order, as the price moves straight away from the
 * current one, is liquidated, with the investment as margin and without fees.
 * Binance shows the whole side's position filled, which agrees unless the
 * liquidation comes before the side's last order.
 */
export function calculateFuturesGrid(
	input: FuturesGridInput,
): FuturesGridEstimate {
	const { currentPrice, investment, levels, lowerPrice, quantity, upperPrice } =
		sizeFuturesGrid(input);
	if (!quantity.gt(0))
		throw new RangeError("Investment is too small for one order per level");
	const { direction, maintenanceMarginRate } = input;
	const isLinear = input.contract === "linear";

	const nearest = levels.reduce((closest, level) =>
		level.minus(currentPrice).abs().lt(closest.minus(currentPrice).abs())
			? level
			: closest,
	);
	const orders = levels.filter((level) => level !== nearest);
	// The prices the orders of a side fill at: a neutral grid's side holds the
	// orders on its side of the price, a long or short grid's every order, those
	// on the far side filled at market.
	const sideFills = (side: PositionSide): Decimal[] => {
		const isLongSide = side === "long";
		if (direction === "neutral")
			return orders.filter((level) =>
				isLongSide ? level.lt(currentPrice) : level.gt(currentPrice),
			);
		return orders.map((level) =>
			(isLongSide ? level.gt(currentPrice) : level.lt(currentPrice))
				? currentPrice
				: level,
		);
	};
	// The liquidation price of a position of `count` orders whose fill prices
	// sum to `fillSum`.
	const positionLiquidation = (
		isLongSide: boolean,
		fillSum: Decimal,
		count: number,
		mmr: Decimal,
	): Decimal | null => {
		// Coins for linear contracts, USD for inverse ones.
		const notional = isLinear ? quantity.times(fillSum) : quantity.times(count);
		// Binance takes an inverse position's entry price as the arithmetic mean
		// of its fill prices.
		const positionQuantity = isLinear
			? quantity.times(count)
			: notional.div(fillSum.div(count));
		assertSupportedGridValue(positionQuantity, "Position quantity", true);
		return liquidationPriceOf(
			input.contract,
			isLongSide,
			positionQuantity,
			notional,
			investment,
			mmr,
		);
	};
	// The price moves straight away from the current price, filling a side's
	// orders one by one, those at one price together. The position is
	// liquidated as soon as its liquidation price is reached: at an order's own
	// price when that order's fill brings it there, or before the next order,
	// which then never fills.
	const sideLiquidation = (
		side: PositionSide,
		mmr: Decimal,
	): Decimal | null => {
		const isLongSide = side === "long";
		const beyond = (price: Decimal, level: Decimal) =>
			isLongSide ? price.gte(level) : price.lte(level);
		const fills = sideFills(side).sort((first, second) =>
			isLongSide ? second.comparedTo(first) : first.comparedTo(second),
		);
		let fillSum = new GridDecimal(0);
		for (const [index, fill] of fills.entries()) {
			fillSum = fillSum.plus(fill);
			const next = fills.at(index + 1);
			if (next?.eq(fill)) continue;
			const price = positionLiquidation(isLongSide, fillSum, index + 1, mmr);
			if (price && beyond(price, fill)) return fill;
			if (!next || (price && beyond(price, next))) return price;
		}
		return null;
	};

	const steps = levels.slice(0, -1).map((lower, index) => {
		const upper = levels[index + 1];
		// A neutral grid trades long below the price and short above it.
		const side: PositionSide =
			direction !== "neutral"
				? direction
				: lower.plus(upper).div(2).lt(currentPrice)
					? "long"
					: "short";
		const openPrice = side === "long" ? lower : upper;
		return gridTrade(
			lower,
			upper,
			side,
			input.contract,
			isLinear ? quantity.times(openPrice) : quantity,
		);
	});
	const trades = extremes(steps, (trade) => trade.profit);
	const stepPercents = extremes(steps, (trade) => trade.stepPercent);

	return {
		liquidations:
			maintenanceMarginRate &&
			(direction === "neutral"
				? (["long", "short"] as const)
				: [direction]
			).map((side) => ({
				price: sideLiquidation(side, maintenanceMarginRate),
				side,
			})),
		lowerPrice,
		orderQuantity: quantity,
		stepPercentMaximum: stepPercents.maximum.stepPercent,
		stepPercentMinimum: stepPercents.minimum.stepPercent,
		tradeMaximum: trades.maximum,
		tradeMinimum: trades.minimum,
		upperPrice,
	};
}
