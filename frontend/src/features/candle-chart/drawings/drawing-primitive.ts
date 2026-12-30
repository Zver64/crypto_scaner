import type {
	IPrimitivePaneRenderer,
	IPrimitivePaneView,
	ISeriesPrimitive,
	ISeriesPrimitiveAxisView,
	Logical,
	SeriesAttachedParameter,
	Time,
} from "lightweight-charts";

import type { ChartDrawingColor } from "@/api/generated/models";
import {
	drawingAreaColors,
	drawingColors,
	drawingHandleColor,
	drawingHandleLineWidth,
	drawingHandleRadius,
	drawingLabelPadding,
	drawingLabelRadius,
	drawingTextColor,
} from "@/features/candle-chart/drawings/config";
import type { DrawingEditor } from "@/features/candle-chart/drawings/editor";
import {
	clipLine,
	clipPolygon,
	distanceToPoint,
} from "@/features/candle-chart/drawings/geometry";
import { drawingKinds } from "@/features/candle-chart/drawings/kinds";
import type { PanelAnchorStore } from "@/features/candle-chart/drawings/panel-anchor-store";
import { drawingCommand } from "@/features/candle-chart/drawings/shortcuts";
import type {
	DrawingCandles,
	DrawingLabel,
	DrawingScene,
	DrawingViewport,
	DrawnDrawing,
	ScreenPoint,
	ScreenSize,
} from "@/features/candle-chart/drawings/types";
import { labelExtent } from "@/features/candle-chart/drawings/viewport";
import { isTextField } from "@/utils/text-field";

export interface DrawingPrimitive extends ISeriesPrimitive<Time> {
	// The chart does not detach series primitives when it removes the series,
	// so the owner calls detached then to remove the event listeners.
	detached(): void;
	setCandles(candles: DrawingCandles): void;
}

// Draws the drawings of the editor on the candle series it is attached to and
// passes the editor the pointer and the keys.
export function createDrawingPrimitive(
	editor: DrawingEditor,
	panelAnchor: PanelAnchorStore,
): DrawingPrimitive {
	let host: SeriesAttachedParameter<Time> | null = null;
	let candles: DrawingCandles | null = null;
	let scene: DrawingScene | null = null;
	let axisViews: ISeriesPrimitiveAxisView[] = [];
	let detach: (() => void) | null = null;

	const viewport = (): DrawingViewport | null => {
		if (host === null || candles === null) return null;
		const { chart, series } = host;
		const timeScale = chart.timeScale();
		return {
			...candles,
			fontSize: chart.options().layout.fontSize,
			pane: chart.paneSize(0),
			positionToX: (position) =>
				timeScale.logicalToCoordinate(position as Logical),
			priceToY: (price) => series.priceToCoordinate(price),
			xToPosition: (x) => timeScale.coordinateToLogical(x),
			yToPrice: (y) => series.coordinateToPrice(y),
		};
	};

	const renderer: IPrimitivePaneRenderer = {
		draw: (target) =>
			target.useMediaCoordinateSpace(({ context, mediaSize }) => {
				if (host === null || scene === null) return;
				const { fontFamily, fontSize } = host.chart.options().layout;
				context.font = `${fontSize}px ${fontFamily}`;
				for (const drawn of scene.drawings) {
					drawDrawing(context, drawn, mediaSize);
					for (const label of drawn.labels) {
						drawLabel(context, label, drawn.drawing.color, fontSize);
					}
				}
				if (scene.handles === null) return;
				context.fillStyle = drawingHandleColor;
				context.strokeStyle = drawingColors[scene.handles.color];
				context.lineWidth = drawingHandleLineWidth;
				for (const { x, y } of scene.handles.points) {
					context.beginPath();
					context.arc(x, y, drawingHandleRadius, 0, 2 * Math.PI);
					context.fill();
					context.stroke();
				}
			}),
	};
	const view: IPrimitivePaneView = {
		renderer: () => renderer,
		zOrder: () => "top",
	};

	return {
		attached(parameter) {
			host = parameter;
			const { chart, requestUpdate } = parameter;
			const element = chart.chartElement();
			let pointerId: number | null = null;

			const place = (event: PointerEvent): ScreenPoint => {
				const { left, top } = element.getBoundingClientRect();
				return {
					x: event.clientX - left - chart.priceScale("left").width(),
					y: event.clientY - top,
				};
			};
			const handleDown = (event: PointerEvent) => {
				const at = viewport();
				// A click with Control is a right click on a Mac. Only the panes and
				// the scales are canvases, unlike the handles between the panes.
				if (
					at === null ||
					!event.isPrimary ||
					event.button !== 0 ||
					event.ctrlKey ||
					!(event.target instanceof HTMLCanvasElement)
				) {
					return;
				}
				pointerId = event.pointerId;
				if (editor.press(place(event), at, event.shiftKey)) {
					// Otherwise a text selected earlier would be copied, not the drawing.
					getSelection()?.removeAllRanges();
				}
			};
			const handleMove = (event: PointerEvent) => {
				const at = viewport();
				if (at === null || !event.isPrimary) return;
				if (pointerId === null && editor.getState().tool === null) return;
				editor.move(place(event), at);
			};
			const handleUp = (event: PointerEvent) => {
				const at = viewport();
				if (event.pointerId !== pointerId) return;
				pointerId = null;
				if (at === null) editor.cancelPress();
				else editor.release(place(event), at);
			};
			const handleCancel = (event: PointerEvent) => {
				if (event.pointerId !== pointerId) return;
				pointerId = null;
				editor.cancelPress();
			};
			const handleKeyDown = (event: KeyboardEvent) => {
				const at = viewport();
				const command = drawingCommand(event);
				if (at === null || command === null || isTextField(event.target)) {
					return;
				}
				// The browser copies a selected text itself.
				if (command === "copy" && getSelection()?.isCollapsed === false) return;
				if (editor.run(command, at)) event.preventDefault();
			};

			element.addEventListener("pointerdown", handleDown);
			window.addEventListener("pointermove", handleMove);
			window.addEventListener("pointerup", handleUp);
			window.addEventListener("pointercancel", handleCancel);
			window.addEventListener("keydown", handleKeyDown);
			const unsubscribe = editor.subscribe(requestUpdate);
			detach = () => {
				element.removeEventListener("pointerdown", handleDown);
				window.removeEventListener("pointermove", handleMove);
				window.removeEventListener("pointerup", handleUp);
				window.removeEventListener("pointercancel", handleCancel);
				window.removeEventListener("keydown", handleKeyDown);
				unsubscribe();
				editor.cancelPress();
				panelAnchor.set(null);
			};
			// Attaching does not redraw the chart.
			requestUpdate();
		},
		detached() {
			detach?.();
			detach = null;
			host = null;
		},
		paneViews: () => [view],
		priceAxisViews: () => axisViews,
		setCandles(next) {
			if (
				candles?.interval === next.interval &&
				candles.slots.history === next.slots.history &&
				candles.slots.end === next.slots.end
			) {
				return;
			}
			candles = next;
			host?.requestUpdate();
		},
		updateAllViews() {
			const current = viewport();
			scene = current && editor.scene(current);
			axisViews = [];
			if (host === null || current === null || scene === null) {
				panelAnchor.set(null);
				return;
			}
			const formatter = host.series.priceFormatter();
			axisViews = scene.drawings.flatMap(({ drawing, points }) => {
				const [point] = points;
				const [saved] = drawing.points;
				return drawingKinds[drawing.kind].priceOnly && point && saved
					? [
							{
								backColor: () => drawingColors[drawing.color],
								coordinate: () => point.y,
								text: () => formatter.format(saved.price),
								textColor: () => drawingTextColor(drawing.color),
							},
						]
					: [];
			});
			const left = host.chart.priceScale("left").width();
			const { selection } = scene;
			panelAnchor.set(
				selection && {
					box: { ...selection, left: selection.left + left },
					pane: { ...current.pane, left, top: 0 },
				},
			);
		},
	};
}

function drawDrawing(
	context: CanvasRenderingContext2D,
	{ area, dashedLines, drawing, lines }: DrawnDrawing,
	pane: ScreenSize,
) {
	if (area !== null) {
		context.beginPath();
		for (const { x, y } of clipPolygon(area, pane)) context.lineTo(x, y);
		context.closePath();
		context.fillStyle = drawingAreaColors[drawing.color];
		context.fill();
	}
	context.strokeStyle = drawingColors[drawing.color];
	context.lineWidth = drawing.width;
	context.lineCap = "butt";
	context.setLineDash([drawing.width, 2 * drawing.width]);
	for (const line of dashedLines) {
		// A side may be millions of dashes long.
		const visible = clipLine(line, pane);
		if (visible === null) continue;
		// The dashes keep their places on the line while the chart scrolls.
		context.lineDashOffset =
			distanceToPoint(line.from, visible.from) % (3 * drawing.width);
		context.beginPath();
		context.moveTo(visible.from.x, visible.from.y);
		context.lineTo(visible.to.x, visible.to.y);
		context.stroke();
	}
	context.setLineDash([]);
	context.lineCap = "round";
	context.beginPath();
	for (const { from, to } of lines) {
		context.moveTo(from.x, from.y);
		context.lineTo(to.x, to.y);
	}
	context.stroke();
}

function drawLabel(
	context: CanvasRenderingContext2D,
	label: DrawingLabel,
	color: ChartDrawingColor,
	fontSize: number,
) {
	const { point, text } = label;
	const width = context.measureText(text).width + 2 * drawingLabelPadding;
	const { height, top } = labelExtent(label, fontSize);
	context.fillStyle = drawingColors[color];
	context.beginPath();
	context.roundRect(
		point.x - width / 2,
		top,
		width,
		height,
		drawingLabelRadius,
	);
	context.fill();
	context.fillStyle = drawingTextColor(color);
	context.textAlign = "center";
	context.textBaseline = "middle";
	context.fillText(text, point.x, top + height / 2);
}
