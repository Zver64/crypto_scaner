import { alpha, type MantineColorScheme, px } from "@mantine/core";
import {
	type CandlestickSeriesPartialOptions,
	CrosshairMode,
	type DeepPartial,
	type HistogramSeriesPartialOptions,
	type LineSeriesPartialOptions,
	LineStyle,
	type PriceLineOptions,
	type PriceScaleOptions,
	type SeriesMarkerBar,
	type TimeChartOptions,
	type UTCTimestamp,
} from "lightweight-charts";

import type {
	ChartMarkersShapePosition,
	ChartPlacement,
} from "@/api/generated/models";
import type {
	SeriesLegendGaps,
	SeriesLegendStyle,
} from "@/components/lightweight-chart";
import { blockPadding } from "@/components/page-block/constants";
import type { ChartMinMaxMarkerOptions } from "@/features/candle-chart/types";
import { resolvedTheme } from "@/theme";
// Pane heights in pixels. The chart grows by one indicator pane height for
// every indicator pane, so the candle pane keeps its height. The heights also
// serve as the pane stretch factors.
export const candlePaneHeight = 200;
export const indicatorPaneHeight = 50;
// Phones size the candle pane as this share of the screen height, never below
// candlePaneHeight, and use taller indicator panes.
export const compactCandlePaneShare = 0.45;
export const compactIndicatorPaneHeight = 70;
// The font size of the chart's scales and labels, smaller on phones. The
// library derives the paddings of the scales from it, so it also narrows them.
export const chartFontSize = { compact: 10, regular: 12 } as const;
// The gaps in the indicator legends of every pane.
export const legendGaps = {
	entry: 8,
	group: 12,
	groupRow: 4,
} satisfies SeriesLegendGaps;
// Request older candles when fewer than this many bars remain on the left.
export const loadOlderThreshold = 10;
export const minVisibleBars = 24;

const { colors, fontFamilyMonospace, lineHeights, spacing, white } =
	resolvedTheme;
const upColor = colors.green[6];
const downColor = colors.red[6];

// The resolved scheme returned by useColorScheme.
type ColorScheme = Exclude<MantineColorScheme, "auto">;

// Colors that depend on the light or dark color scheme.
const schemeColors = {
	dark: {
		background: colors.dark[7],
		crosshairLabel: colors.dark[4],
		grid: colors.dark[5],
		text: colors.dark[0],
	},
	light: {
		background: white,
		crosshairLabel: colors.gray[7],
		grid: colors.gray[3],
		text: colors.gray[7],
	},
};
type SchemeColors = (typeof schemeColors)[ColorScheme];

// Translucent so the volume bars stay behind the candles visually.
export const volumeColors = {
	down: alpha(downColor, 0.4),
	up: alpha(upColor, 0.4),
} as const;

// A price measurement: a translucent area between its points and a label with
// the change, colored by its direction.
export const priceMeasureColors = {
	down: { area: alpha(downColor, 0.2), label: downColor },
	up: { area: alpha(upColor, 0.2), label: upColor },
} as const;
export const priceMeasureLabelColor = white;
// The padding inside the label and its gap from the area, in pixels.
export const priceMeasureLabelPadding = 4;
export const priceMeasureLabelGap = 4;

export const barSpacing = 7.5;

// The price axis width, fixed so that changing labels do not move the chart:
// it fits the eight characters of the axis price format.
const priceScaleWidth = 72;

function chartOptionsFor({
	background,
	crosshairLabel,
	grid,
	text,
}: SchemeColors) {
	return {
		// Snaps to the open, high, low, or close of a candle, not only its close.
		crosshair: {
			horzLine: { labelBackgroundColor: crosshairLabel },
			mode: CrosshairMode.MagnetOHLC,
			vertLine: { labelBackgroundColor: crosshairLabel },
		},
		grid: { horzLines: { color: grid }, vertLines: { color: grid } },
		layout: {
			background: { color: background },
			panes: { separatorColor: grid },
			textColor: text,
		},
		leftPriceScale: { borderColor: grid },
		rightPriceScale: { borderColor: grid, minimumWidth: priceScaleWidth },
		timeScale: {
			barSpacing,
			borderColor: grid,
			minBarSpacing: 2,
			secondsVisible: false,
		},
	} satisfies DeepPartial<TimeChartOptions>;
}

export const chartOptions = {
	dark: chartOptionsFor(schemeColors.dark),
	light: chartOptionsFor(schemeColors.light),
} satisfies Record<ColorScheme, DeepPartial<TimeChartOptions>>;

export const candleSeriesOptions = {
	borderVisible: false,
	downColor,
	upColor,
	wickDownColor: downColor,
	wickUpColor: upColor,
} satisfies CandlestickSeriesPartialOptions;

export const candlePriceScaleOptions = {
	// Library defaults leave 20% empty above and 10% below the candles.
	scaleMargins: { bottom: 0.05, top: 0.05 },
} satisfies DeepPartial<PriceScaleOptions>;

// Prominent rise/fall arrows and sideways circles, using the app palette.
export const entryMarkerOptions = {
	color: colors.green[6],
	position: "belowBar",
	shape: "arrowUp",
	size: 2,
} satisfies Omit<SeriesMarkerBar<UTCTimestamp>, "time">;

export const exitMarkerOptions = {
	color: colors.red[6],
	position: "aboveBar",
	shape: "arrowDown",
	size: 2,
} satisfies Omit<SeriesMarkerBar<UTCTimestamp>, "time">;

export const markMarkerOptions = {
	color: colors.yellow[6],
	position: "aboveBar",
	shape: "circle",
	size: 2,
} satisfies Omit<SeriesMarkerBar<UTCTimestamp>, "time">;

// Where markers shapes put their points: above or below the candles, or the
// values of the line they sit on.
export const shapeMarkerPositions = {
	above: "aboveBar",
	below: "belowBar",
} satisfies Record<
	ChartMarkersShapePosition,
	SeriesMarkerBar<UTCTimestamp>["position"]
>;

// A custom id puts the volume bars on their own hidden overlay price scale,
// which indicators of volumes share.
const volumePriceScaleId = "volume";

export const volumeSeriesOptions = {
	lastValueVisible: false,
	priceFormat: { type: "volume" },
	priceLineVisible: false,
	priceScaleId: volumePriceScaleId,
} satisfies HistogramSeriesPartialOptions;

export const volumePriceScaleOptions = {
	// Volume bars use the bottom 20% of the candle pane, like TradingView.
	scaleMargins: { bottom: 0, top: 0.8 },
} satisfies DeepPartial<PriceScaleOptions>;

const overlayIndicatorSeriesOptions = {
	crosshairMarkerVisible: false,
	// Moving averages and similar lines should not hide the candles.
	lineWidth: 1,
	// The price axis keeps only the candle labels; overlay values are in the
	// legend.
	lastValueVisible: false,
	priceLineVisible: false,
} satisfies LineSeriesPartialOptions;

// A compared price is drawn like an overlay, on the left price scale.
export const comparisonSeriesOptions = {
	...overlayIndicatorSeriesOptions,
	color: colors.orange[6],
	priceScaleId: "left",
} satisfies LineSeriesPartialOptions;

const volumeIndicatorSeriesOptions = {
	...overlayIndicatorSeriesOptions,
	priceScaleId: volumePriceScaleId,
} satisfies LineSeriesPartialOptions;

const segmentsOptions = {
	crosshairMarkerVisible: false,
	lastValueVisible: false,
	lineWidth: 2,
	priceLineVisible: false,
} satisfies LineSeriesPartialOptions;

// Segments shapes, on the scale of their placement.
export const segmentsShapeSeriesOptions = {
	overlay: segmentsOptions,
	pane: segmentsOptions,
	volume: { ...segmentsOptions, priceScaleId: volumePriceScaleId },
} satisfies Record<ChartPlacement, LineSeriesPartialOptions>;

// The series a fill or markers on a line lie on, which draws nothing itself,
// on the scale of their placement.
const carrierOptions = {
	crosshairMarkerVisible: false,
	lastValueVisible: false,
	lineVisible: false,
	priceLineVisible: false,
} satisfies LineSeriesPartialOptions;

export const carrierSeriesOptions = {
	overlay: carrierOptions,
	pane: carrierOptions,
	volume: { ...carrierOptions, priceScaleId: volumePriceScaleId },
} satisfies Record<ChartPlacement, LineSeriesPartialOptions>;

// A line series joins all its points and colors each join with the color of
// its first point, so the point before a gap colors the join transparent.
export const lineGapColor = "transparent";

// The opacity of area fills, like the 90% transparency of the TradingView
// SUPERTREND fill.
export const areaFillOpacity = 0.1;

const paneIndicatorSeriesOptions = {
	crosshairMarkerVisible: false,
	// Pane values are in the legend.
	lastValueVisible: false,
	lineWidth: 2,
	priceLineVisible: false,
} satisfies LineSeriesPartialOptions;

// Line shapes, by their placement.
export const lineShapeSeriesOptions = {
	overlay: overlayIndicatorSeriesOptions,
	pane: paneIndicatorSeriesOptions,
	volume: volumeIndicatorSeriesOptions,
} satisfies Record<ChartPlacement, LineSeriesPartialOptions>;

// The legends of the indicator panes, drawn on the canvas with the text style
// and the left inset of the legend over the candle pane, which lies on the edge
// of the chart except on phones.
const paneLegendBaseStyle = {
	fontFamily: fontFamilyMonospace,
	gaps: legendGaps,
	left: 0,
	lineHeight: Number(lineHeights.xs),
	top: 2,
} satisfies SeriesLegendStyle;

export const paneLegendStyle = {
	compact: {
		...paneLegendBaseStyle,
		left: Number(px(spacing[blockPadding.base])),
	},
	regular: paneLegendBaseStyle,
} satisfies Record<keyof typeof chartFontSize, SeriesLegendStyle>;

export const paneIndicatorPriceScaleOptions = {
	autoScale: true,
	// A small margin keeps the edge level labels, such as RSI 70, unclipped.
	scaleMargins: { bottom: 0.08, top: 0.08 },
} satisfies DeepPartial<PriceScaleOptions>;

function priceLineOptionsFor(color: string) {
	return {
		axisLabelVisible: true,
		color,
		lineStyle: LineStyle.Dashed,
		lineWidth: 1,
	} satisfies Partial<PriceLineOptions>;
}

// Pane reference levels, such as RSI 30 and 70.
export const paneIndicatorLevelOptions = {
	dark: priceLineOptionsFor(schemeColors.dark.grid),
	light: priceLineOptionsFor(schemeColors.light.grid),
} satisfies Record<ColorScheme, Partial<PriceLineOptions>>;

function priceLevelLineOptions(color: string) {
	return { ...priceLineOptionsFor(color), axisLabelVisible: false };
}

// Price levels across the candles without axis labels: the lower bound green
// and the upper bound red; the steps between them are fainter, green below the
// current price and red above it.
export const priceLevelOptions = {
	lower: priceLevelLineOptions(upColor),
	stepAbove: priceLevelLineOptions(alpha(downColor, 0.45)),
	stepBelow: priceLevelLineOptions(alpha(upColor, 0.45)),
	upper: priceLevelLineOptions(downColor),
} satisfies Record<
	"lower" | "stepAbove" | "stepBelow" | "upper",
	Partial<PriceLineOptions>
>;

// Axis labels for the visible minimum and maximum prices, without a line.
export const minMaxPriceLineOptions = {
	dark: { ...priceLineOptionsFor(schemeColors.dark.text), lineVisible: false },
	light: {
		...priceLineOptionsFor(schemeColors.light.text),
		lineVisible: false,
	},
} satisfies Record<ColorScheme, Partial<PriceLineOptions>>;

function minMaxMarkerOptionsFor(color: string) {
	return {
		max: { color, position: "aboveBar", shape: "arrowDown" },
		min: { color, position: "belowBar", shape: "arrowUp" },
	} satisfies ChartMinMaxMarkerOptions;
}

// Markers with the visible minimum and maximum prices on their candles.
export const minMaxMarkerOptions = {
	dark: minMaxMarkerOptionsFor(schemeColors.dark.text),
	light: minMaxMarkerOptionsFor(schemeColors.light.text),
} satisfies Record<ColorScheme, ChartMinMaxMarkerOptions>;
