import type {
	AutoscaleInfoProvider,
	CandlestickData,
	HistogramData,
	LineData,
	SeriesMarkerBar,
	UTCTimestamp,
	WhitespaceData,
} from "lightweight-charts";
import type { ReactNode } from "react";

import type {
	CandleInterval,
	ChartIndicatorLevel,
	ChartIndicatorScale,
	ChartPageResponse,
	ChartPlacement,
	ChartShape,
} from "@/api/generated/models";
import type {
	SeriesFillPoint,
	SeriesItems,
} from "@/components/lightweight-chart";
import type { ChartDrawings } from "@/features/candle-chart/drawings/types";

export interface PriceCandle {
	open_time: string;
	open: number;
	high: number;
	low: number;
	close: number;
	volume: number;
}
// A chart in two parts: the history, which keeps its reference while new
// prices replace only the end, and the end with the newest candles and what
// they calculated. A chart that does not change has no end.
export interface ChartParts {
	history: ChartEnd & Pick<ChartPageResponse, "panes">;
	end?: ChartEnd;
}
export interface ChartEnd extends Pick<ChartPageResponse, "shapes"> {
	candles: readonly PriceCandle[];
}
// The candles of a chart compared with another one.
export type ComparedCandles = Record<
	"history" | "end",
	Pick<ChartEnd, "candles">
>;
export type ChartConnection = "connecting" | "connected" | "disconnected";
export type ChartFreshness = "waiting" | "fresh" | "stale" | "recovering";

export interface PriceHistorySnapshot {
	candleCount: number;
	// The close of the latest candle.
	currentPrice?: number;
	// The candles and indicator shapes ready to draw, created with the snapshot
	// so they keep their references until the snapshot data changes.
	series: ChartSeriesData;
	// Markers on the candles, such as the trades of a backtest.
	markers?: readonly ChartMarker[];
	connection: ChartConnection;
	freshness: ChartFreshness;
	error?: string;
	hasMore: boolean;
	isLoading: boolean;
	isLoadingMore: boolean;
}
export interface PriceHistorySource {
	getSnapshot(interval: CandleInterval): PriceHistorySnapshot;
	subscribe(listener: () => void): () => void;
	// Selects the interval on screen; a live source streams only that interval.
	show(interval: CandleInterval): void;
	loadOlder(interval: CandleInterval): void;
}
// The price of another instrument, drawn over the candles as a line on its own
// left price scale.
export interface PriceComparison {
	label: string;
	// The line aligned with the candle slots of the interval, empty while the
	// comparison is disabled or has no data. It keeps its reference until its
	// data changes.
	getLine(interval: CandleInterval): ChartLineData;
	subscribe(listener: () => void): () => void;
	// The source streams the comparison only while it is enabled.
	setEnabled(enabled: boolean): void;
}
// Number resolution of the values on a price or value scale.
export interface ValueResolution {
	base: number;
	fractionDigits: number;
	minMove: number;
}
// A line aligned with the candle slots, such as the compared price.
export interface ChartLineData {
	data: SeriesItems<ChartIndicatorSlot>;
	// The resolution of the line's scale.
	resolution: ValueResolution;
}
// Between data with the same history, only the ends differ.
export interface ChartSeriesData {
	history: ChartSeriesHistory;
	// Candle slots, with whitespace for missing candles.
	candles: SeriesItems<ChartCandleSlot>;
	volumes: SeriesItems<ChartVolumeSlot>;
	priceResolution: ValueResolution;
	// The panes below the candles, top to bottom.
	panes: readonly ChartPaneData[];
	// The shapes the indicators are drawn with, in the order they arrive.
	shapes: readonly ChartShapeData[];
	// The markers among the shapes; the list keeps its reference while none of
	// them changes.
	markers: readonly ChartMarkersShapeData[];
	units: ChartUnits;
}
// The units the library gets the values of the scales in: of the volume bars
// and of each pane below the candles. Prices are always given as they are.
export interface ChartUnits {
	volume: number;
	panes: readonly number[];
}
// The drawn history of a chart, created once and reused by every end.
export interface ChartSeriesHistory {
	source: ChartParts["history"];
	candles: readonly ChartCandleSlot[];
	candleTimes: ReadonlySet<UTCTimestamp>;
	volumes: readonly ChartVolumeSlot[];
	panes: readonly ChartPaneData[];
	smallestPrice: number;
	largestVolume: number;
	shapes: readonly ChartShapeHistory[];
}
export interface ChartShapeHistory {
	id: string;
	// The whole shape with what the end of the chart calculated.
	draw(end: ChartShapeEnd): ChartShapeData;
}
export interface ChartShapeEnd {
	shape?: ChartShape;
	slots: readonly ChartCandleSlot[];
	// Whether the whole chart has a candle at a time.
	hasCandle(time: UTCTimestamp): boolean;
	priceResolution: ValueResolution;
}
// One pane below the candles.
export interface ChartPaneData {
	key: string;
	// Fits the pane to its visible values and the scale levels. It is kept
	// from the previous snapshot while the scale does not change, so live
	// updates do not reconfigure the series of the pane.
	autoscaleInfoProvider: AutoscaleInfoProvider;
	scale: ChartIndicatorScale;
}
// Where a shape is drawn: over the candles on their price scale, over the
// volume bars on their scale, or in a pane below the candles, which has an
// autoscale of its own. Pane 0 holds the candles.
export interface ChartShapePlace {
	placement: ChartPlacement;
	pane: number;
	autoscaleInfoProvider?: AutoscaleInfoProvider;
}
// A shape whose values count for the unit of its scale.
interface ChartScaleShape extends ChartShapePlace {
	id: string;
	// The largest magnitude the shape has on its scale.
	largest: number;
	// The resolution of its values; an overlay line shares the candles'.
	resolution: ValueResolution;
}
// Colors are Mantine theme color tokens, resolved where they are drawn.
export type ChartShapeData =
	| ChartLineShapeData
	| ChartAreaShapeData
	| ChartMarkersShapeData
	| ChartSegmentsShapeData;
export interface ChartLineShapeData extends ChartScaleShape {
	kind: "line";
	indicator: string;
	title: string;
	color: string;
	// Aligned with the candle slots; a point with a color of its own carries
	// it.
	data: SeriesItems<ChartLineSlot>;
	// The levels of its pane, drawn by the first line of each pane.
	levels: readonly ChartIndicatorLevel[];
}
// Areas are drawn only over the candles, whose scale has no unit.
export interface ChartAreaShapeData extends ChartShapePlace {
	kind: "area";
	id: string;
	// The values of the area, as the data of the series the fill lies on.
	values: SeriesItems<ChartIndicatorSlot>;
	// Aligned with the candle slots.
	points: SeriesItems<SeriesFillPoint>;
}
export interface ChartMarkersShapeData extends ChartScaleShape {
	kind: "markers";
	indicator: string;
	title: string;
	color: string;
	position: ChartMarker["position"];
	// The value of each marker by the candle it is drawn on.
	values: ReadonlyMap<UTCTimestamp, number>;
	// The values of the line the markers on a line sit on, in time order, as
	// the data of the series that carries them.
	onLine: readonly LineData<UTCTimestamp>[];
	// The candles of the markers drawn on the candles, in time order.
	onCandles: readonly UTCTimestamp[];
}
export interface ChartSegmentsShapeData extends ChartScaleShape {
	kind: "segments";
	color: string;
	// The points of the segments in time order as the data of one line
	// series: segments sharing a point meet there, and the end of a segment
	// followed by a gap colors the join to the next segment transparent.
	data: SeriesItems<LineData<UTCTimestamp>>;
}
// Entry and exit times of trades, arrows under and over their candles, and
// other marked times, circles over their candles.
interface ChartMarkerGroup {
	times: readonly string[];
	options: Omit<ChartMarker, "time">;
}
export interface ChartTradeMarkers {
	groups?: readonly ChartMarkerGroup[];
	entries: readonly string[];
	exits: readonly string[];
	marks?: readonly string[];
}
export interface PriceHistoryChartProps {
	// More buttons after the interval switch.
	actions?: ReactNode;
	// Adds a toggle that draws the comparison line.
	comparison?: PriceComparison;
	// The user's drawings, shown over the candles.
	drawings?: ChartDrawings;
	// Adds the toolbar that draws and edits them and has the ruler. Without it, a
	// button opens the chart over the whole screen, where the toolbar is.
	drawingsEditable?: boolean;
	// Immutable snapshots have no connection status or current live candle.
	live?: boolean;
	// Stretches the chart over the free height of its flex column parent,
	// keeping its fixed height as the minimum.
	fillHeight?: boolean;
	// The interval on screen, held by the owner of the chart.
	interval: CandleInterval;
	// Restricts the interval switch to these intervals.
	intervals?: readonly CandleInterval[];
	onIntervalChange(interval: CandleInterval): void;
	// Drawn across the candles without affecting the price scale, such as the
	// levels of a grid. Ascending and distinct; the first and last are the bounds.
	priceLevels?: readonly number[];
	source: PriceHistorySource;
	symbol: string;
}

export type ChartCandle = CandlestickData<UTCTimestamp>;
// A point of a price measurement: a price of a candle.
export interface PriceMeasurePoint {
	time: UTCTimestamp;
	price: number;
}
// A measurement between two points; its end follows the pointer until it is
// done.
export interface PriceMeasure {
	from: PriceMeasurePoint;
	to: PriceMeasurePoint;
	done: boolean;
}
export type ChartCandleSlot = ChartCandle | WhitespaceData<UTCTimestamp>;
export type ChartMarker = SeriesMarkerBar<UTCTimestamp>;
// A price of a candle, such as its high.
interface ChartPricePoint {
	price: number;
	time: UTCTimestamp;
}
// The lowest low and the highest high of the visible candles.
export interface ChartMinMax {
	max: ChartPricePoint;
	min: ChartPricePoint;
}
export type ChartMinMaxMarkerOptions = Record<
	keyof ChartMinMax,
	Omit<ChartMarker, "time">
>;
export type ChartVolumeSlot =
	| HistogramData<UTCTimestamp>
	| WhitespaceData<UTCTimestamp>;
export type ChartIndicatorSlot =
	| LineData<UTCTimestamp>
	| WhitespaceData<UTCTimestamp>;
export type ChartLineSlot =
	// The join of a point with a gap to the next point is not drawn.
	(LineData<UTCTimestamp> & { gap?: true }) | WhitespaceData<UTCTimestamp>;

// One entry of the indicator legend over the chart.
export interface ChartLegendItem {
	key: string;
	title: string;
	color: string;
	value: string | null;
}
// The legend entries of one indicator.
export interface ChartLegendGroup {
	indicator: string;
	items: readonly ChartLegendItem[];
}
// The legend of one pane, in which every shape of the pane with a title has
// its entry.
export interface ChartPaneLegend {
	// Pane 0 holds the candles.
	pane: number;
	// The id of the first of these shapes, whose series draws the legend of a
	// pane below the candles.
	owner: string;
	groups: readonly ChartLegendGroup[];
}
