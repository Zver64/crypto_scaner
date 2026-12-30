import type Decimal from "decimal.js";
import type { ComponentProps } from "react";

import type { GridLimitsResponse } from "@/api/generated/models";
import type { SegmentedValueGroup } from "@/components/segmented-value-group";
import type { ArithmeticSpotGridEstimate } from "@/features/instrument-analysis/grid-estimator/calculator/arithmetic-spot-grid";
import type {
	FuturesGridEstimate,
	FuturesGridInput,
} from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";
import type { GeometricSpotGridEstimate } from "@/features/instrument-analysis/grid-estimator/calculator/geometric-spot-grid";
import type {
	GridInput,
	GridType,
	PositionDirection,
} from "@/features/instrument-analysis/grid-estimator/calculator/types";

export type SpotGridEstimate =
	| ArithmeticSpotGridEstimate
	| GeometricSpotGridEstimate;

export interface GridCalculation<Estimate> {
	error: string | null;
	estimate: Estimate | null;
}

export type SpotGridCalculation = GridCalculation<SpotGridEstimate>;

export interface GridProfitSplit {
	cleanProfit: string;
	// Net return of the trade relative to its order, e.g. "0.52% per trade".
	cleanReturnPercent: string;
	cleanSegmentPercent: number;
	feeCost: string;
	feeSegmentPercent: number;
	feeShareOfGross: string;
	isLoss: boolean;
	// Names the trade by its grid step: the lowest or the highest when trades
	// differ, or just the grid step. Absent without an estimate.
	label?: string;
	// The price step of the trade, e.g. "0.52%"; absent without an estimate.
	stepPercent?: string;
}

/** The amounts of one grid trade, in the margin currency. */
export interface GridTradeAmounts {
	grossProfit: Decimal;
	profit: Decimal;
	profitPercent: Decimal;
	stepPercent: Decimal;
}

export type ProfitSplitRow = ComponentProps<
	typeof SegmentedValueGroup
>["rows"][number];

/** Theme colors of the profit bar segments. */
export interface ProfitSplitColors {
	fee: string;
	profit: string;
}

export type PriceRounding = "ceil" | "floor" | undefined;

/**
 * The price both markups are measured from and, for spot grids, the price
 * range a Binance spot grid bot accepts. Without the Binance limits the anchor
 * is the latest hourly close and the prices are not limited.
 */
export interface GridBounds {
	anchor: number | null;
	lowerMarkupMax: number;
	maxPrice: Decimal | null;
	minPrice: Decimal | null;
	tickSize: Decimal | null;
	upperMarkupMax: number;
}

export interface GridRecommendation {
	input: GridInput;
	lowerMarkup: number;
	upperMarkup: number;
}

export interface FuturesGridOptions {
	currentPrice: number | null;
	direction: PositionDirection;
	gridType: GridType;
	leverage: number;
}

/** What a futures grid takes from its contract rather than from the form. */
export type FuturesContractTerms = Pick<
	FuturesGridInput,
	"contract" | "lot" | "maintenanceMarginRate" | "maxLeverage"
>;

export interface LiquidationRangeBarLayout {
	// Positions along the bar, in percent of its width.
	currentPosition: number | null;
	gridEndPosition: number;
	gridStartPosition: number;
	// Whether any liquidation price lies inside the grid range.
	isInsideGrid: boolean;
	// In the order of the liquidations the layout was made for.
	liquidationPositions: (number | null)[];
	summary: string;
}

export interface GridEstimateValues {
	// The quantity of every order of a futures grid; null for spot grids.
	orderQuantity: string | null;
	profitSplits: GridProfitSplit[];
}

export type FuturesMarket = "usdm" | "coinm";

export type GridMarket = "spot" | FuturesMarket;

/** A spot, USDT-M, or COIN-M estimate, formatted for display. */
export interface GridMarketEstimate {
	error: string | null;
	futuresEstimate: FuturesGridEstimate | null;
	values: GridEstimateValues;
}

export type GridEstimatorFormValues = GridInput & {
	// Futures only.
	direction: PositionDirection;
	gridType: GridType;
	// Futures only.
	leverage: number;
	lowerMarkup: number;
	markup: number;
	rangePercent: number;
};

// One market's calculator: the values its inputs hold and the input its
// estimate and chart levels are calculated from.
export type GridMarketFormValues = GridEstimatorFormValues & {
	// The latest hourly close when the market was built; its bounds start from
	// it without the Binance limits.
	close: number | null;
	// The typed prices, grid count, and investment as last accepted.
	committed: GridInput;
	// Whether the user changed the market's values on this page; new ranges
	// recalculate only the step and the grid count of an edited market.
	edited: boolean;
};

// The calculator of a coin page: every market and the selected one.
export interface GridCalculatorFormValues {
	// The readiness and volatility ranges the values were built for.
	builtFor: string;
	// The default minimum step of those ranges, marked on the step slider.
	defaultRangePercent: number;
	market: GridMarket;
	markets: Record<GridMarket, GridMarketFormValues>;
}

// What the calculator is built from when its data is ready or new volatility
// ranges arrive.
export interface GridCalculatorBuild {
	builtFor: string;
	// The latest hourly close.
	close: number | null;
	dailyVolatilityPercent: number | undefined;
	gridLimits: GridLimitsResponse | null;
	hourlyVolatilityPercent: number | undefined;
}

export type GridInputField = keyof GridInput;

export type GridRangeValues = Pick<
	GridEstimatorFormValues,
	"gridType" | "lowerPrice" | "rangePercent" | "upperPrice"
>;

export type GridCountCapRange = Pick<
	GridRangeValues,
	"gridType" | "lowerPrice" | "upperPrice"
>;

/** Returns the most grids the calculator derives for a range. */
export type GridCountCap = (range: GridCountCapRange) => number;

/** A range's grid count, or the kept count and why none was derived. */
export interface GridRangeCount {
	error: string | null;
	gridCount: string;
}
