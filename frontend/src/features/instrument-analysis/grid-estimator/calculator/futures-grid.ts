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
export const FUTURES_GRID_FEE_RATE = new GridDecimal("0.0002");
// A general maintenance margin rate rather than a per-symbol exchange bracket,
// conservative for most symbols' first bracket.
export const FUTURES_GRID_MAINTENANCE_MARGIN_RATE = new GridDecimal("0.01");
export const FUTURES_GRID_MAX_LEVERAGE = 15;

// Linear contracts are margined and settled in the quote currency; inverse
// contracts have a fixed USD notional and are margined and settled in the coin.
export type FuturesContract = "linear" | "inverse";

export interface FuturesGridInput extends GridInput {
	contract: FuturesContract;
	// The price the bot starts at; orders on its far side fill at market.
	currentPrice: number;
	direction: PositionDirection;
	gridType: GridType;
	leverage: number;
	// The quantity step of an order: in coins for linear contracts, or the
	// contract value in USD for inverse ones. Null leaves quantities unrounded.
	lot: Decimal | null;
	maintenanceMarginRate: Decimal;
}

// Amounts are in the margin currency: the quote for linear contracts, the
// coin for inverse ones.
export interface FuturesGridTrade {
	grossProfit: Decimal;
	profit: Decimal;
	profitPercent: Decimal;
	// The price step of the trade relative to its lower price, in percent.
	stepPercent: Decimal;
}

export interface FuturesGridEstimate {
	// Null when the position can never be liquidated.
	liquidationPrice: Decimal | null;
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
	direction: PositionDirection,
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

/**
 * Estimates a futures grid the way Binance sizes and checks it. Every order
 * holds the same quantity: the investment over the margin one unit of it
 * needs (coins for linear contracts, USD for inverse ones), rounded down to
 * the lot. Orders sit on every level but the one nearest the current price;
 * those on its far side fill at market when the bot starts. The liquidation
 * price is that of the whole position, every order filled, with the
 * investment as margin and without fees.
 */
export function calculateFuturesGrid(
	input: FuturesGridInput,
): FuturesGridEstimate {
	const { gridCount, investment, lowerPrice, upperPrice } =
		parseGridInput(input);
	if (!Number.isFinite(input.currentPrice) || input.currentPrice <= 0) {
		throw new RangeError("Current price must be a positive number");
	}
	if (
		!Number.isFinite(input.leverage) ||
		input.leverage < 1 ||
		input.leverage > FUTURES_GRID_MAX_LEVERAGE
	) {
		throw new RangeError(
			`Leverage must be from 1 to ${FUTURES_GRID_MAX_LEVERAGE}`,
		);
	}
	const currentPrice = new GridDecimal(input.currentPrice);
	const isLong = input.direction === "long";

	const levels = gridLevels(lowerPrice, upperPrice, gridCount, input.gridType);
	const isLinear = input.contract === "linear";
	const position = {
		direction: input.direction,
		leverage: input.leverage,
		price: currentPrice,
	};
	const one = new GridDecimal(1);
	const unitMargin = isLinear
		? usdmGridMargin(levels, position, one)
		: coinmGridMargin(levels, position, one);
	const exactQuantity = investment.div(unitMargin);
	// Coins of each order for linear contracts, USD for inverse ones.
	const quantity = input.lot
		? exactQuantity.toNearest(input.lot, GridDecimal.ROUND_DOWN)
		: exactQuantity;
	if (!quantity.gt(0))
		throw new RangeError("Investment is too small for one order per level");

	const nearest = levels.reduce((closest, level) =>
		level.minus(currentPrice).abs().lt(closest.minus(currentPrice).abs())
			? level
			: closest,
	);
	const filledAtMarket = (price: Decimal) =>
		isLong ? price.gt(currentPrice) : price.lt(currentPrice);
	let positionQuantity = new GridDecimal(0);
	let notional = new GridDecimal(0);
	for (const level of levels) {
		if (level === nearest) continue;
		const fillPrice = filledAtMarket(level) ? currentPrice : level;
		positionQuantity = positionQuantity.plus(
			isLinear ? quantity : quantity.div(fillPrice),
		);
		notional = notional.plus(isLinear ? quantity.times(fillPrice) : quantity);
	}
	assertSupportedGridValue(positionQuantity, "Position quantity", true);
	const liquidationPrice = liquidationPriceOf(
		input.contract,
		isLong,
		positionQuantity,
		notional,
		investment,
		input.maintenanceMarginRate,
	);

	const steps = levels.slice(0, -1).map((lower, index) => {
		const upper = levels[index + 1];
		const openPrice = isLong ? lower : upper;
		return gridTrade(
			lower,
			upper,
			input.direction,
			input.contract,
			isLinear ? quantity.times(openPrice) : quantity,
		);
	});
	const trades = extremes(steps, (trade) => trade.profit);
	const stepPercents = extremes(steps, (trade) => trade.stepPercent);

	return {
		liquidationPrice,
		lowerPrice,
		orderQuantity: quantity,
		stepPercentMaximum: stepPercents.maximum.stepPercent,
		stepPercentMinimum: stepPercents.minimum.stepPercent,
		tradeMaximum: trades.maximum,
		tradeMinimum: trades.minimum,
		upperPrice,
	};
}
