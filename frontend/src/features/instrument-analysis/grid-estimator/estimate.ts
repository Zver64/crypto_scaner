import type Decimal from "decimal.js";

import type {
	GridLimitsResponse,
	SpotGridLimits,
} from "@/api/generated/models";
import { validPositiveNumber } from "@/features/instrument-analysis/grid-estimator/bounds";
import { calculateArithmeticSpotGrid } from "@/features/instrument-analysis/grid-estimator/calculator/arithmetic-spot-grid";
import {
	calculateFuturesGrid,
	FUTURES_GRID_MAINTENANCE_MARGIN_RATE,
	type FuturesContract,
	type FuturesGridEstimate,
	type FuturesGridCountFits,
	type FuturesGridLiquidation,
	futuresGridCountFits,
} from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";
import { calculateGeometricSpotGrid } from "@/features/instrument-analysis/grid-estimator/calculator/geometric-spot-grid";
import {
	GridDecimal,
	gridLevels,
	parseGridCount,
	parseGridDecimal,
} from "@/features/instrument-analysis/grid-estimator/calculator/grid";
import {
	BINANCE_GRID_MIN_COUNT,
	gridMaxCount,
	marketGridCountLimitParams,
} from "@/features/instrument-analysis/grid-estimator/calculator/grid-count-limit";
import {
	coinmGridMinimumInvestment,
	spotGridMinimumInvestment,
	usdmGridMinimumInvestment,
} from "@/features/instrument-analysis/grid-estimator/calculator/minimum-investment";
import type {
	GridInput,
	GridType,
} from "@/features/instrument-analysis/grid-estimator/calculator/types";
import {
	FUTURES_CONTRACTS,
	RANGE_BAR_PADDING,
	TRADE_COMPARISON_DIGITS,
} from "@/features/instrument-analysis/grid-estimator/config";
import type {
	FuturesGridOptions,
	GridCalculation,
	GridCalculatorFormValues,
	GridEstimateValues,
	FuturesMarket,
	GridMarket,
	GridMarketEstimate,
	GridProfitSplit,
	GridTradeAmounts,
	LiquidationRangeBarLayout,
	ProfitSplitColors,
	ProfitSplitRow,
	SpotGridCalculation,
	SpotGridEstimate,
} from "@/features/instrument-analysis/grid-estimator/types";
import { formatNumber } from "@/utils/number-format";

export function isInverseMarket(market: GridMarket): boolean {
	return market !== "spot" && FUTURES_CONTRACTS[market] === "inverse";
}

/** Returns the currency a market's grid is margined in. */
export function marginAsset(market: GridMarket, baseAsset: string): string {
	return isInverseMarket(market) ? baseAsset : "USDT";
}

/** Returns the currency a market's prices are quoted in. */
export function priceAsset(market: GridMarket): string {
	return isInverseMarket(market) ? "USD" : "USDT";
}

/** Returns the smallest per-trade step of an estimate, in percent. */
export function spotGridMinimumStepPercent(estimate: SpotGridEstimate): number {
	return (
		"stepPercent" in estimate
			? estimate.stepPercent
			: estimate.stepPercentMinimum
	).toNumber();
}

// Runs a grid calculation once every input field is filled, reporting a
// rejected input as an error rather than throwing.
function calculateGrid<Estimate>(
	input: GridInput,
	calculate: () => Estimate,
): GridCalculation<Estimate> | null {
	if (!Object.values(input).every((value) => value.length > 0)) return null;
	try {
		return { estimate: calculate(), error: null };
	} catch (error) {
		return {
			estimate: null,
			error:
				error instanceof Error ? error.message : "Invalid calculator input",
		};
	}
}

export function calculateSpotGridInput(
	input: GridInput,
	gridType: GridType,
): SpotGridCalculation | null {
	return calculateGrid(input, () =>
		gridType === "geometric"
			? calculateGeometricSpotGrid(input)
			: calculateArithmeticSpotGrid(input),
	);
}

/**
 * Calculates a futures grid with the general maintenance margin rate. `lot`
 * is the market's quantity step (see `FuturesGridInput`), or null without its
 * Binance limits.
 */
export function calculateFuturesGridInput(
	input: GridInput,
	{ currentPrice, ...options }: FuturesGridOptions,
	contract: FuturesContract,
	lot: Decimal | null,
): GridCalculation<FuturesGridEstimate> | null {
	return calculateGrid(input, () => {
		if (currentPrice === null)
			throw new RangeError("The current price is unavailable");
		return calculateFuturesGrid({
			...input,
			...options,
			contract,
			currentPrice,
			lot,
			maintenanceMarginRate: FUTURES_GRID_MAINTENANCE_MARGIN_RATE,
		});
	});
}

// The quantity of a futures grid's orders: coins for USDT-M, and contracts
// for COIN-M, or USD without its contract value.
function contractsText(contracts: Decimal): string {
	return formatAmount(contracts, contracts.eq(1) ? "contract" : "contracts");
}

function orderQuantityText(
	market: FuturesMarket,
	quantity: Decimal,
	baseAsset: string,
	lot: Decimal | null,
): string {
	const amount =
		market === "usdm"
			? formatAmount(quantity, baseAsset)
			: lot
				? contractsText(quantity.div(lot))
				: formatAmount(quantity, "USD");
	return `Order quantity: ${amount}`;
}

// The quantity step of a futures market's orders: the USDT-M lot step in
// coins, or the COIN-M contract value in USD; null without its limits.
function futuresLot(
	market: Exclude<GridMarket, "spot">,
	limits: GridLimitsResponse | null,
): Decimal | null {
	const lot =
		market === "usdm" ? limits?.usdm?.step_size : limits?.coinm?.contract_size;
	return validPositiveNumber(lot) ? new GridDecimal(lot) : null;
}

function profitSplit(
	unit: string,
	{ grossProfit, profit, profitPercent, stepPercent }: GridTradeAmounts,
	label: string,
): GridProfitSplit {
	const feeCost = grossProfit.minus(profit);
	const feeShareOfGross = feeCost.div(grossProfit).times(100);
	const feeSegmentPercent = feeShareOfGross.gte(100)
		? 100
		: feeShareOfGross.lte(0)
			? 0
			: feeShareOfGross.toNumber();

	return {
		cleanProfit: formatAmount(profit, unit),
		cleanReturnPercent: `${formatNumber(profitPercent.toFixed())}% per trade`,
		cleanSegmentPercent: 100 - feeSegmentPercent,
		feeCost: formatAmount(feeCost, unit),
		feeSegmentPercent,
		feeShareOfGross: `${formatNumber(feeShareOfGross.toFixed())}% of gross`,
		isLoss: profit.lt(0),
		label,
		stepPercent: `${formatNumber(stepPercent.toFixed())}%`,
	};
}

function sameValue(left: Decimal, right: Decimal): boolean {
	return left
		.toSignificantDigits(TRADE_COMPARISON_DIGITS)
		.eq(right.toSignificantDigits(TRADE_COMPARISON_DIGITS));
}

// Splits the lowest- and highest-profit trades, labelled by their grid steps,
// or one trade when both earn the same at the same step.
function tradeProfitSplits(
	unit: string,
	lowest: GridTradeAmounts,
	highest: GridTradeAmounts,
): GridProfitSplit[] {
	const isSame =
		sameValue(lowest.grossProfit, highest.grossProfit) &&
		sameValue(lowest.profit, highest.profit) &&
		sameValue(lowest.profitPercent, highest.profitPercent) &&
		sameValue(lowest.stepPercent, highest.stepPercent);
	return isSame
		? [profitSplit(unit, lowest, "Grid step")]
		: [
				profitSplit(unit, lowest, "Lowest grid step"),
				profitSplit(unit, highest, "Highest grid step"),
			];
}

export function spotGridProfitSplits(
	estimate: SpotGridEstimate,
): GridProfitSplit[] {
	const trade = (
		stepPercent: Decimal,
		profit: Decimal,
		profitPercent: Decimal,
	): GridTradeAmounts => ({
		grossProfit: estimate.allocationPerBuy.times(stepPercent).div(100),
		profit,
		profitPercent,
		stepPercent,
	});
	if ("cycleProfit" in estimate) {
		return [
			profitSplit(
				"USDT",
				trade(
					estimate.stepPercent,
					estimate.cycleProfit,
					estimate.cycleProfitPercent,
				),
				"Grid step",
			),
		];
	}
	return tradeProfitSplits(
		"USDT",
		trade(
			estimate.stepPercentMinimum,
			estimate.cycleProfitMinimum,
			estimate.cycleProfitMinimumPercent,
		),
		trade(
			estimate.stepPercentMaximum,
			estimate.cycleProfitMaximum,
			estimate.cycleProfitMaximumPercent,
		),
	);
}

export function formatAmount(value: Decimal | number, unit: string): string {
	return `${formatNumber(typeof value === "number" ? value : value.toFixed())} ${unit}`;
}

export function spotGridEstimateValues(
	estimate: SpotGridEstimate | null,
): GridEstimateValues {
	if (!estimate) return emptyEstimateValues("USDT");
	return { orderQuantity: null, profitSplits: spotGridProfitSplits(estimate) };
}

function emptyEstimateValues(unit: string): GridEstimateValues {
	const zero = formatAmount(0, unit);
	return {
		orderQuantity: null,
		profitSplits: [
			{
				cleanProfit: zero,
				cleanReturnPercent: "0% per trade",
				cleanSegmentPercent: 0,
				feeCost: zero,
				feeSegmentPercent: 0,
				feeShareOfGross: "0% of gross",
				isLoss: false,
			},
		],
	};
}

/**
 * Formats the lowest- and highest-profit trades in `unit`, the margin
 * currency, or one trade when both earn the same.
 */
export function futuresGridEstimateValues(
	estimate: FuturesGridEstimate | null,
	market: FuturesMarket,
	baseAsset: string,
	lot: Decimal | null,
): GridEstimateValues {
	const unit = marginAsset(market, baseAsset);
	if (!estimate) return emptyEstimateValues(unit);
	return {
		orderQuantity: orderQuantityText(
			market,
			estimate.orderQuantity,
			baseAsset,
			lot,
		),
		profitSplits: tradeProfitSplits(
			unit,
			estimate.tradeMinimum,
			estimate.tradeMaximum,
		),
	};
}

/** Returns the rows of the profit-per-trade bars. */
export function profitSplitRows(
	splits: readonly GridProfitSplit[],
	colors: ProfitSplitColors,
): ProfitSplitRow[] {
	return splits.map((split) => ({
		ariaLabel: `${split.label ?? "Every trade"}: fees ${split.feeCost}, ${split.feeShareOfGross} profit; ${split.isLoss ? "net loss" : "clean profit"} ${split.cleanProfit}, ${split.cleanReturnPercent}`,
		items: [
			{
				color: "orange",
				label: "Fees",
				secondaryValue: split.feeShareOfGross,
				value: split.feeCost,
			},
			{
				color: split.isLoss ? "red" : "green",
				label: split.isLoss ? "Net loss" : "Profit",
				secondaryValue: split.cleanReturnPercent,
				value: split.cleanProfit,
			},
		],
		key: split.label ?? "every-trade",
		label: split.label,
		summary: split.stepPercent,
		segments: [
			{ color: colors.fee, key: "fees", percentage: split.feeSegmentPercent },
			{
				color: colors.profit,
				key: "clean-profit",
				percentage: split.cleanSegmentPercent,
			},
		],
	}));
}

// Describes how far a liquidation price sits from the grid.
function liquidationSummary(
	lowerPrice: Decimal,
	upperPrice: Decimal,
	liquidationPrice: Decimal | null,
): string {
	if (liquidationPrice === null) return "No liquidation";
	if (liquidationPrice.lt(lowerPrice))
		return `Liquidation ${formatNumber(
			lowerPrice.minus(liquidationPrice).div(lowerPrice).times(100).toFixed(),
			2,
		)}% below the lower price`;
	if (liquidationPrice.gt(upperPrice))
		return `Liquidation ${formatNumber(
			liquidationPrice.minus(upperPrice).div(upperPrice).times(100).toFixed(),
			2,
		)}% above the upper price`;
	return "Liquidation inside the grid range";
}

/**
 * Places the grid range, the current price, and the liquidation prices of a
 * grid's sides on one horizontal scale that spans them all, and describes how
 * far each liquidation price sits from the grid.
 */
export function liquidationRangeBar(
	lowerPrice: Decimal,
	upperPrice: Decimal,
	currentPrice: number | null,
	liquidations: readonly FuturesGridLiquidation[],
): LiquidationRangeBarLayout {
	const liquidationPrices = liquidations.map(({ price }) => price);
	const lower = lowerPrice.toNumber();
	const upper = upperPrice.toNumber();
	const liquidationNumbers = liquidationPrices.map(
		(price) => price?.toNumber() ?? null,
	);
	const prices = [lower, upper, currentPrice, ...liquidationNumbers].filter(
		(price): price is number => price !== null && Number.isFinite(price),
	);
	const minimum = Math.min(...prices);
	const span = Math.max(...prices) - minimum;
	const padding = span * RANGE_BAR_PADDING;
	const position = (price: number) =>
		span > 0 ? ((price - minimum + padding) / (span + 2 * padding)) * 100 : 50;

	return {
		currentPosition:
			currentPrice !== null && Number.isFinite(currentPrice)
				? position(currentPrice)
				: null,
		gridEndPosition: position(upper),
		gridStartPosition: position(lower),
		isInsideGrid: liquidationPrices.some(
			(price) => price?.gte(lowerPrice) === true && price.lte(upperPrice),
		),
		liquidationPositions: liquidationNumbers.map((price) =>
			price === null ? null : position(price),
		),
		summary: liquidationPrices
			.map((price) => liquidationSummary(lowerPrice, upperPrice, price))
			.join("; "),
	};
}

/**
 * Calculates the estimate of the selected market's grid; COIN-M amounts are in
 * `baseAsset`. Futures order quantities follow the market's Binance lot.
 */
export function gridMarketEstimate(
	market: GridMarket,
	input: GridInput,
	options: FuturesGridOptions,
	baseAsset: string,
	limits: GridLimitsResponse | null,
): GridMarketEstimate {
	if (market === "spot") {
		const calculation = calculateSpotGridInput(input, options.gridType);
		return {
			error: calculation?.error ?? null,
			futuresEstimate: null,
			values: spotGridEstimateValues(calculation?.estimate ?? null),
		};
	}
	const lot = futuresLot(market, limits);
	const calculation = calculateFuturesGridInput(
		input,
		options,
		FUTURES_CONTRACTS[market],
		lot,
	);
	const futuresEstimate = calculation?.estimate ?? null;
	return {
		error: calculation?.error ?? null,
		futuresEstimate,
		values: futuresGridEstimateValues(futuresEstimate, market, baseAsset, lot),
	};
}

/**
 * Returns the grid counts within `gridCounts` nearest to the input's at which
 * a futures grid's orders spend the investment fully, or null for spot, for a
 * futures grid without its lot or current price, or without `gridCounts`.
 */
export function gridMarketCountFits(
	market: GridMarket,
	input: GridInput,
	{ currentPrice, ...options }: FuturesGridOptions,
	limits: GridLimitsResponse | null,
	gridCounts: GridCountRange | null,
): FuturesGridCountFits | null {
	if (market === "spot" || currentPrice === null || !gridCounts) return null;
	return futuresGridCountFits(
		{
			...input,
			...options,
			contract: FUTURES_CONTRACTS[market],
			currentPrice,
			lot: futuresLot(market, limits),
			maintenanceMarginRate: FUTURES_GRID_MAINTENANCE_MARGIN_RATE,
		},
		gridCounts.min,
		gridCounts.max,
	);
}

// The ascending price levels of a grid, or null while its range is invalid or
// too narrow to keep its levels apart as numbers. Spot and futures grids share
// their levels.
export function gridPriceLevels(
	{ gridCount, lowerPrice, upperPrice }: GridInput,
	gridType: GridType,
): number[] | null {
	let levels: number[];
	try {
		levels = gridLevels(
			parseGridDecimal(lowerPrice, "Lower price"),
			parseGridDecimal(upperPrice, "Upper price"),
			parseGridCount(gridCount),
			gridType,
		).map((level) => level.toNumber());
	} catch {
		return null;
	}
	return levels.every(
		(level, index) => index === 0 || level > levels[index - 1],
	)
		? levels
		: null;
}

// The price levels of the selected market's committed grid, which the chart
// draws.
export function gridCalculatorLevels({
	market,
	markets,
}: GridCalculatorFormValues): number[] | null {
	const { committed, gridType } = markets[market];
	return gridPriceLevels(committed, gridType);
}

// The levels of a grid rounded to the tick size, as Binance places them, or
// null while the range or the grid count is invalid.
function tickGridLevels(
	{ gridCount, lowerPrice, upperPrice }: GridInput,
	gridType: GridType,
	tickSize: Decimal,
): Decimal[] | null {
	try {
		const lower = parseGridDecimal(lowerPrice, "Lower price");
		const upper = parseGridDecimal(upperPrice, "Upper price");
		if (!upper.gt(lower)) return null;
		const levels = gridLevels(
			lower,
			upper,
			parseGridCount(gridCount),
			gridType,
		).map((level) => level.toNearest(tickSize, GridDecimal.ROUND_HALF_UP));
		return levels[0].gt(0) ? levels : null;
	} catch {
		return null;
	}
}

// Calculates a minimum investment from the grid's levels rounded to
// `tickSize` and the reference `price`, rounded up to `decimals`, by default
// the tick size's.
function binanceMinimum(
	input: GridInput,
	gridType: GridType,
	{ price, tickSize }: { price: number; tickSize: number },
	calculate: (levels: Decimal[], price: Decimal) => Decimal,
	decimals?: number,
): Decimal | null {
	if (!validPositiveNumber(price) || !validPositiveNumber(tickSize))
		return null;
	const tick = new GridDecimal(tickSize);
	const levels = tickGridLevels(input, gridType, tick);
	return (
		levels &&
		calculate(levels, new GridDecimal(price)).toDecimalPlaces(
			decimals ?? tick.decimalPlaces(),
			GridDecimal.ROUND_UP,
		)
	);
}

function orderLimits({
	min_notional,
	min_qty,
	step_size,
}: Pick<SpotGridLimits, "min_notional" | "min_qty" | "step_size">) {
	return {
		minNotional: new GridDecimal(min_notional),
		minQty: new GridDecimal(min_qty),
		stepSize: new GridDecimal(step_size),
	};
}

/**
 * Returns the smallest investment a Binance grid bot accepts for the market's
 * grid, in its margin currency: spot at the average price, futures at the
 * mark price. USDT amounts are rounded up to the tick size's decimals, coin
 * amounts to the contract's `equal_qty_precision`. Null without the market's
 * Binance limits or a valid range.
 */
export function gridMinimumInvestment(
	market: GridMarket,
	input: GridInput,
	{ direction, gridType, leverage }: Omit<FuturesGridOptions, "currentPrice">,
	limits: GridLimitsResponse | null,
): Decimal | null {
	if (market === "spot") {
		const spot = limits?.spot;
		return spot
			? binanceMinimum(
					input,
					gridType,
					{ price: spot.average_price, tickSize: spot.tick_size },
					(levels, price) =>
						spotGridMinimumInvestment(levels, price, orderLimits(spot)),
				)
			: null;
	}
	if (market === "usdm") {
		const usdm = limits?.usdm;
		return usdm
			? binanceMinimum(
					input,
					gridType,
					{ price: usdm.mark_price, tickSize: usdm.tick_size },
					(levels, price) =>
						usdmGridMinimumInvestment(
							levels,
							{ direction, leverage, price },
							orderLimits(usdm),
						),
				)
			: null;
	}
	const coinm = limits?.coinm;
	return coinm
		? binanceMinimum(
				input,
				gridType,
				{ price: coinm.mark_price, tickSize: coinm.tick_size },
				(levels, price) =>
					coinmGridMinimumInvestment(
						levels,
						{ direction, leverage, price },
						{
							contractSize: new GridDecimal(coinm.contract_size),
							minQty: new GridDecimal(coinm.min_qty),
						},
					),
				coinm.equal_qty_precision,
			)
		: null;
}

/** The grid counts a Binance grid bot accepts for a range. */
export interface GridCountRange {
	max: number;
	min: number;
	// Whether the range is too narrow for any grid, when `max` is the
	// market's cap, as Binance shows it.
	tooNarrow: boolean;
}

/**
 * Returns the grid counts a Binance grid bot of the market accepts for a
 * range, or null without the market's Binance limits or a valid range.
 */
export function gridCountRange(
	market: GridMarket,
	{ lowerPrice, upperPrice }: Pick<GridInput, "lowerPrice" | "upperPrice">,
	gridType: GridType,
	limits: GridLimitsResponse | null,
): GridCountRange | null {
	const params = marketGridCountLimitParams(market, limits);
	if (!params) return null;
	let max: number;
	try {
		max = gridMaxCount(
			parseGridDecimal(upperPrice, "Upper price"),
			parseGridDecimal(lowerPrice, "Lower price"),
			gridType,
			params,
		);
	} catch {
		return null;
	}
	const tooNarrow = max < BINANCE_GRID_MIN_COUNT;
	return {
		max: tooNarrow ? params.cap : max,
		min: BINANCE_GRID_MIN_COUNT,
		tooNarrow,
	};
}
