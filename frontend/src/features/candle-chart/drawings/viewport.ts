import type { ChartDrawing, ChartDrawingPoint } from "@/api/generated/models";
import { itemAt } from "@/components/lightweight-chart";
import {
	drawingHitDistance,
	drawingLabelGap,
	drawingLabelPadding,
	drawingPasteOffset,
	drawingSnapDistance,
	drawingTouchDistance,
} from "@/features/candle-chart/drawings/config";
import {
	distanceToLine,
	distanceToPoint,
	insidePolygon,
	visibleBox,
} from "@/features/candle-chart/drawings/geometry";
import { drawingKinds } from "@/features/candle-chart/drawings/kinds";
import {
	positionTime,
	shiftTime,
	timePosition,
} from "@/features/candle-chart/drawings/time-position";
import type {
	DrawingHit,
	DrawingLabel,
	DrawingViewport,
	DrawnDrawing,
	PricedPoint,
	ScreenBox,
	ScreenPoint,
} from "@/features/candle-chart/drawings/types";
import {
	isChartCandle,
	nearestCandlePrice,
} from "@/features/candle-chart/utils";

// A drawing on the screen, or null while its place is unknown.
export function drawnDrawing(
	viewport: DrawingViewport,
	drawing: ChartDrawing,
): DrawnDrawing | null {
	const { priceOnly, shape } = drawingKinds[drawing.kind];
	const points: PricedPoint[] = [];
	for (const { price, time } of drawing.points) {
		const x = priceOnly ? viewport.pane.width / 2 : timeToX(viewport, time);
		const y = viewport.priceToY(price);
		if (x === null || y === null) return null;
		points.push({ price, x, y });
	}
	return { ...shape(points, viewport, drawing), drawing, points };
}

// Where a point is on the screen, or null while it is unknown.
export function placeOf(
	viewport: DrawingViewport,
	{ price, time }: ChartDrawingPoint,
): ScreenPoint | null {
	const x = timeToX(viewport, time);
	const y = viewport.priceToY(price);
	return x === null || y === null ? null : { x, y };
}

function timeToX(viewport: DrawingViewport, time: string): number | null {
	const position = timePosition(viewport, time);
	return position === null ? null : viewport.positionToX(position);
}

// The time and price at a place on the screen. A price of the candle there
// that is close enough replaces the price under the pointer.
export function pointAt(
	viewport: DrawingViewport,
	{ x, y }: ScreenPoint,
): ChartDrawingPoint | null {
	const position = viewport.xToPosition(x);
	const price = viewport.yToPrice(y);
	if (position === null || price === null) return null;
	const time = positionTime(viewport, position);
	if (time === null) return null;
	const candle = itemAt(viewport.slots, position);
	if (!isChartCandle(candle)) return { price, time };
	const candlePrice = nearestCandlePrice(candle, price);
	const candleY = viewport.priceToY(candlePrice);
	const snaps =
		candleY !== null && Math.abs(candleY - y) <= drawingSnapDistance;
	return { price: snaps ? candlePrice : price, time };
}

// The drawing with one point moved to another one. Within the same candle the
// point keeps its exact time.
export function withMovedPoint(
	viewport: DrawingViewport,
	drawing: ChartDrawing,
	index: number,
	target: ChartDrawingPoint,
): ChartDrawing {
	const { priceOnly } = drawingKinds[drawing.kind];
	const points = drawing.points.map((point, pointIndex) => {
		if (pointIndex !== index) return point;
		const sameCandle =
			timePosition(viewport, point.time) ===
			timePosition(viewport, target.time);
		return {
			price: target.price,
			time: priceOnly || sameCandle ? point.time : target.time,
		};
	});
	return { ...drawing, points };
}

// The whole drawing moved as the pointer moved from one place to another. The
// first place is a time and a price, since the chart may move meanwhile.
export function movedDrawing(
	viewport: DrawingViewport,
	drawing: ChartDrawing,
	from: ChartDrawingPoint,
	at: ScreenPoint,
): ChartDrawing {
	const fromPosition = timePosition(viewport, from.time);
	const position = viewport.xToPosition(at.x);
	const price = viewport.yToPrice(at.y);
	if (fromPosition === null || position === null || price === null) {
		return drawing;
	}
	return shiftedDrawing(
		viewport,
		drawing,
		position - fromPosition,
		price - from.price,
	);
}

function shiftedDrawing(
	{ interval }: DrawingViewport,
	drawing: ChartDrawing,
	candles: number,
	priceChange: number,
): ChartDrawing {
	const { priceOnly } = drawingKinds[drawing.kind];
	return {
		...drawing,
		points: drawing.points.map(({ price, time }) => ({
			price: price + priceChange,
			time: priceOnly ? time : shiftTime(time, candles, interval),
		})),
	};
}

// A copy a little right of and under the drawing.
export function offsetCopy(
	viewport: DrawingViewport,
	drawing: ChartDrawing,
	id: string,
): ChartDrawing | null {
	const [point] = drawing.points;
	const y = point === undefined ? null : viewport.priceToY(point.price);
	const start = viewport.xToPosition(0);
	const end = viewport.xToPosition(drawingPasteOffset);
	if (point === undefined || y === null || start === null || end === null) {
		return null;
	}
	const price = viewport.yToPrice(y + drawingPasteOffset);
	if (price === null) return null;
	return {
		...shiftedDrawing(
			viewport,
			drawing,
			Math.max(1, end - start),
			price - point.price,
		),
		id,
	};
}

// The top and the height of a label. A badge stands clear of its point, a plain
// text is closer to it.
export function labelExtent(
	{ point, side }: DrawingLabel,
	fontSize: number,
): { top: number; height: number } {
	if (side === "above-left") {
		return {
			height: fontSize,
			top: point.y - drawingLabelPadding - fontSize,
		};
	}
	const height = fontSize + 2 * drawingLabelPadding;
	return {
		height,
		top:
			side === "above"
				? point.y - drawingLabelGap - height
				: point.y + drawingLabelGap,
	};
}

// The visible place of a drawing with its labels.
export function drawingBox(
	{ area, dashedLines, labels, lines }: DrawnDrawing,
	{ fontSize, pane }: DrawingViewport,
): ScreenBox | null {
	const labelLines = labels.map((label) => {
		const { height, top } = labelExtent(label, fontSize);
		const { x } = label.point;
		return { from: { x, y: top }, to: { x, y: top + height } };
	});
	return visibleBox([...lines, ...dashedLines, ...labelLines], area, pane);
}

// What is under the pointer: a point of the selected drawing, then a line,
// then an area. The selected drawing goes first, then the ones drawn on top.
export function hitDrawing(
	drawn: readonly DrawnDrawing[],
	selectedId: string | null,
	at: ScreenPoint,
): DrawingHit | null {
	const ordered = hitOrder(drawn, selectedId);
	const [first] = ordered;
	const selected = first?.drawing.id === selectedId ? first : undefined;
	if (selected) {
		const index = selected.points.findIndex(
			(point) => distanceToPoint(at, point) <= drawingHitDistance,
		);
		if (index !== -1) {
			return { drawing: selected.drawing, part: { index, kind: "point" } };
		}
	}
	const onLine = ordered.find(({ dashedLines, lines }) =>
		[...lines, ...dashedLines].some(
			(line) => distanceToLine(at, line) <= drawingHitDistance,
		),
	);
	if (onLine) return { drawing: onLine.drawing, part: { kind: "line" } };
	return hitArea(ordered, at);
}

// What is under a finger, which covers more than the pointer of a mouse: the
// closest point of any drawing, then the closest line, then an area. Among
// equally close ones the order is the same.
export function hitDrawingByFinger(
	drawn: readonly DrawnDrawing[],
	selectedId: string | null,
	at: ScreenPoint,
): DrawingHit | null {
	const ordered = hitOrder(drawn, selectedId);
	const points = ordered.flatMap(({ drawing, points }) =>
		points.map((point, index): ReachableHit => ({
			distance: distanceToPoint(at, point),
			hit: { drawing, part: { index, kind: "point" } },
		})),
	);
	const lines = ordered.flatMap(({ dashedLines, drawing, lines }) =>
		[...lines, ...dashedLines].map((line): ReachableHit => ({
			distance: distanceToLine(at, line),
			hit: { drawing, part: { kind: "line" } },
		})),
	);
	return closestHit(points) ?? closestHit(lines) ?? hitArea(ordered, at);
}

interface ReachableHit {
	distance: number;
	hit: DrawingHit;
}

function closestHit(hits: readonly ReachableHit[]): DrawingHit | null {
	let closest: ReachableHit | null = null;
	for (const item of hits) {
		if (
			item.distance <= drawingTouchDistance &&
			(closest === null || item.distance < closest.distance)
		) {
			closest = item;
		}
	}
	return closest?.hit ?? null;
}

// The selected drawing, then the others from the top one down.
function hitOrder(
	drawn: readonly DrawnDrawing[],
	selectedId: string | null,
): DrawnDrawing[] {
	const selected = drawn.find(({ drawing }) => drawing.id === selectedId);
	return [
		...(selected ? [selected] : []),
		...drawn.filter((item) => item !== selected).reverse(),
	];
}

function hitArea(
	ordered: readonly DrawnDrawing[],
	at: ScreenPoint,
): DrawingHit | null {
	const onArea = ordered.find(
		({ area }) => area !== null && insidePolygon(at, area),
	);
	return onArea ? { drawing: onArea.drawing, part: { kind: "area" } } : null;
}
