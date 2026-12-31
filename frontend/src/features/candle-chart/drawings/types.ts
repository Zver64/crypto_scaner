import type {
	CandleInterval,
	ChartDrawing,
	ChartDrawingKind,
	ChartDrawingPoint,
} from "@/api/generated/models";
import type { SeriesItems } from "@/components/lightweight-chart";
import type { ChartCandleSlot } from "@/features/candle-chart/types";

// Places on the candle pane are in pixels from its top left corner.
export interface ScreenPoint {
	x: number;
	y: number;
}
// A point of a drawing with its exact saved price.
export interface PricedPoint extends ScreenPoint {
	price: number;
}
export interface ScreenSize {
	width: number;
	height: number;
}
export interface ScreenLine {
	from: ScreenPoint;
	to: ScreenPoint;
}
export interface ScreenBox extends ScreenSize {
	left: number;
	top: number;
}

// The tool the pointer uses on the chart: the ruler or a drawing.
export type ChartTool = "measure" | ChartDrawingKind;

// What the panel of a drawing changes.
export type DrawingSettings = Pick<
	ChartDrawing,
	"color" | "extended" | "intervals" | "width"
>;

// A created drawing has no before, a deleted one has no after.
export type DrawingChange =
	| { before: null; after: ChartDrawing }
	| { before: ChartDrawing; after: ChartDrawing | null };

// Saves changes and takes them back.
export interface DrawingHistory {
	commit(change: DrawingChange): void;
	undo(): void;
	redo(): void;
}

export interface ChartDrawings {
	canRedo: boolean;
	canUndo: boolean;
	history: DrawingHistory;
	items: readonly ChartDrawing[];
	// Until the saved drawings arrive, nothing can be drawn.
	loaded: boolean;
	// While locked, no drawing can be moved or deleted.
	locked: boolean;
	setLocked(locked: boolean): void;
}

// The scales of the candle pane. A position is the index of a candle slot,
// which continues before the first and after the last one.
export interface ChartScales {
	pane: ScreenSize;
	positionToX(position: number): number | null;
	xToPosition(x: number): number | null;
	priceToY(price: number): number | null;
	yToPrice(y: number): number | null;
}

export interface DrawingCandles {
	interval: CandleInterval;
	slots: SeriesItems<ChartCandleSlot>;
}

export interface DrawingViewport extends ChartScales, DrawingCandles {
	// The font size of the chart, which the size of the labels depends on.
	fontSize: number;
	// Formats a price as the price axis does.
	formatPrice(price: number): string;
}

// A text in a badge over or under a point, or a plain one that ends just over
// it.
export interface DrawingLabel {
	point: ScreenPoint;
	side: "above" | "below" | "above-left";
	text: string;
}

// A price that the price axis shows, and its place there.
export interface AxisPrice {
	price: number;
	y: number;
}

// What a drawing consists of on the screen. The dashed lines and the area may
// reach very far outside the pane.
export interface DrawingShape {
	lines: ScreenLine[];
	dashedLines: ScreenLine[];
	// The outline of the filled area.
	area: ScreenPoint[] | null;
	labels: DrawingLabel[];
	axisPrices: AxisPrice[];
}

// A drawing where it is on the screen.
export interface DrawnDrawing extends DrawingShape {
	drawing: ChartDrawing;
	points: PricedPoint[];
}

export type DrawingPart =
	| { kind: "point"; index: number }
	| { kind: "line" }
	| { kind: "area" };

export interface DrawingHit {
	drawing: ChartDrawing;
	part: DrawingPart;
}

// The crosshair a finger aims with: the point it is at and its place.
export interface DrawingCrosshair {
	point: ChartDrawingPoint;
	place: ScreenPoint;
}

export interface DrawingScene {
	crosshair: DrawingCrosshair | null;
	// In drawing order, the unfinished drawing last.
	drawings: DrawnDrawing[];
	// The points of the selected or unfinished drawing.
	handles: { color: ChartDrawing["color"]; points: ScreenPoint[] } | null;
	// The visible place of the selected drawing.
	selection: ScreenBox | null;
}

// Where the panel of the selected drawing is placed, on the whole chart.
export interface DrawingPanelAnchor {
	box: ScreenBox;
	// The candle pane, which the panel stays inside.
	pane: ScreenBox;
}

export type DrawingCommand =
	| "cancel"
	| "copy"
	| "paste"
	| "redo"
	| "remove"
	| "undo";
