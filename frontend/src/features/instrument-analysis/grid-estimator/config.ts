import type { FuturesContract } from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";
import { GridDecimal } from "@/features/instrument-analysis/grid-estimator/calculator/grid";
import type {
	GridType,
	PositionDirection,
} from "@/features/instrument-analysis/grid-estimator/calculator/types";
import type {
	FuturesMarket,
	GridMarket,
} from "@/features/instrument-analysis/grid-estimator/types";

// Calculator tabs, in order.
export const GRID_MARKET_TABS: readonly { label: string; value: GridMarket }[] =
	[
		{ label: "Spot", value: "spot" },
		{ label: "USDT-M", value: "usdm" },
		{ label: "COIN-M", value: "coinm" },
	];

// Starting markup of both the upper and the lower price, in percent.
export const DEFAULT_MARKUP_PERCENT = 10;
export const UPPER_MARKUP_MAX_PERCENT = 100;
export const LOWER_MARKUP_MAX_PERCENT = 50;
// Slider caps when the Binance limits allow more: the lower price stays above
// zero, and the upper price goes no further than triple the average price.
export const LOWER_MARKUP_LIMIT_PERCENT = 99;
export const UPPER_MARKUP_LIMIT_PERCENT = 200;
export const DEFAULT_GRID_COUNT = "40";
// The default range widens beyond the default markup to fit this many steps.
export const DEFAULT_RANGE_MINIMUM_GRIDS = 2;
// The default minimum step moves from the hourly range towards the daily range
// as their ratio grows from the low to the high value, up to this share of the
// way.
export const DEFAULT_STEP_LOW_RANGE_RATIO = 3;
export const DEFAULT_STEP_HIGH_RANGE_RATIO = 8;
export const DEFAULT_STEP_MAX_POSITION = 0.75;
export const DEFAULT_INVESTMENT = "1000";
// Investment buttons, in USDT; COIN-M grids invest their worth in the coin.
export const INVESTMENT_PRESETS = ["500", "1000", "2000"] as const;

export const tickRounding = {
	ceil: GridDecimal.ROUND_CEIL,
	floor: GridDecimal.ROUND_FLOOR,
	halfExpand: GridDecimal.ROUND_HALF_UP,
};

// Binance grid bots keep their orders inside this share of the deviation the
// exchange's percent price filter allows.
export const BINANCE_GRID_FILTER_SHARE = 0.85;
// How far from the average price the range may go when a symbol has no
// percent price filter.
export const BINANCE_GRID_FALLBACK_DEVIATION = 0.5;

// The contract each futures market trades; inverse contracts are margined in
// the coin.
export const FUTURES_CONTRACTS: Record<FuturesMarket, FuturesContract> = {
	usdm: "linear",
	coinm: "inverse",
};

// Share of the shown span added on each side, so markers at the ends stay
// visible.
export const RANGE_BAR_PADDING = 0.05;

// Significant digits two trades are compared at: geometric grid levels differ
// from equal ratios only far below them.
export const TRADE_COMPARISON_DIGITS = 20;

export const GRID_TYPE_OPTIONS: { label: string; value: GridType }[] = [
	{ label: "Arithmetic", value: "arithmetic" },
	{ label: "Geometric", value: "geometric" },
];

export const DIRECTION_OPTIONS: { label: string; value: PositionDirection }[] =
	[
		{ label: "Short", value: "short" },
		{ label: "Long", value: "long" },
		{ label: "Neutral", value: "neutral" },
	];

// The width of the grid count buttons beside its input, in pixels, enough for
// a three-digit count.
export const GRID_COUNT_FIT_WIDTH = 48;
