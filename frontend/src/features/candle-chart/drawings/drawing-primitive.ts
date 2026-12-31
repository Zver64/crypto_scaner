import {
	type CrosshairOptions,
	type IPrimitivePaneRenderer,
	type IPrimitivePaneView,
	type ISeriesPrimitive,
	type ISeriesPrimitiveAxisView,
	type Logical,
	type SeriesAttachedParameter,
	type Time,
	TrackingModeExitMode,
} from "lightweight-charts";

import type { ChartDrawingColor } from "@/api/generated/models";
import {
	crosshairDash,
	drawingAreaColors,
	drawingColors,
	drawingHandleColor,
	drawingHandleLineWidth,
	drawingHandleRadius,
	drawingLabelPadding,
	drawingLabelRadius,
	drawingTextColor,
	textColorOn,
} from "@/features/candle-chart/drawings/config";
import type { DrawingEditor } from "@/features/candle-chart/drawings/editor";
import {
	clipLine,
	clipPolygon,
	distanceToPoint,
} from "@/features/candle-chart/drawings/geometry";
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
import { formatChartTime } from "@/features/candle-chart/utils";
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
	let priceAxisViews: ISeriesPrimitiveAxisView[] = [];
	let timeAxisViews: ISeriesPrimitiveAxisView[] = [];
	let detach: (() => void) | null = null;

	const viewport = (): DrawingViewport | null => {
		if (host === null || candles === null) return null;
		const { chart, series } = host;
		const timeScale = chart.timeScale();
		return {
			...candles,
			fontSize: chart.options().layout.fontSize,
			formatPrice: (price) => series.priceFormatter().format(price),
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
				const { crosshair, layout } = host.chart.options();
				const { fontFamily, fontSize } = layout;
				context.font = `${fontSize}px ${fontFamily}`;
				for (const drawn of scene.drawings) {
					drawDrawing(context, drawn, mediaSize);
					for (const label of drawn.labels) {
						drawLabel(context, label, drawn.drawing.color, fontSize);
					}
				}
				if (scene.handles !== null) {
					context.fillStyle = drawingHandleColor;
					context.strokeStyle = drawingColors[scene.handles.color];
					context.lineWidth = drawingHandleLineWidth;
					for (const { x, y } of scene.handles.points) {
						context.beginPath();
						context.arc(x, y, drawingHandleRadius, 0, 2 * Math.PI);
						context.fill();
						context.stroke();
					}
				}
				if (scene.crosshair !== null) {
					drawCrosshair(context, scene.crosshair.place, crosshair, mediaSize);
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
			// A finger held on the chart turns on the library's crosshair until the
			// next tap. It must not stay after a press of a drawing tool or one that
			// starts to aim, which is known only when the finger is lifted. The
			// library reads the option after that, on touchend.
			const chooseTrackingExit = () => {
				const exitMode =
					editor.tookClick() || editor.getState().grab === "aim"
						? TrackingModeExitMode.OnTouchEnd
						: TrackingModeExitMode.OnNextTap;
				if (chart.options().trackingMode.exitMode !== exitMode) {
					chart.applyOptions({ trackingMode: { exitMode } });
				}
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
				const finger = event.pointerType === "touch";
				const taken = finger
					? editor.touch(place(event), at)
					: editor.press(place(event), at, event.shiftKey);
				// Otherwise a text selected earlier would be copied, not the drawing.
				if (taken) getSelection()?.removeAllRanges();
				if (finger) chooseTrackingExit();
			};
			// Two fingers zoom the chart, wherever the second one comes down.
			const handleSecondFinger = (event: PointerEvent) => {
				if (event.isPrimary || pointerId === null) return;
				pointerId = null;
				editor.cancelPress();
			};
			const handleMove = (event: PointerEvent) => {
				const at = viewport();
				if (at === null || !event.isPrimary) return;
				// Only a mouse moves over the chart without a press.
				if (
					pointerId === null &&
					(event.pointerType === "touch" || editor.getState().tool === null)
				) {
					return;
				}
				editor.move(place(event), at);
			};
			const handleUp = (event: PointerEvent) => {
				const at = viewport();
				if (event.pointerId !== pointerId) return;
				pointerId = null;
				if (at === null) editor.cancelPress();
				else editor.release(place(event), at);
				if (event.pointerType === "touch") chooseTrackingExit();
			};
			// A tap of a drawing tool may show the panel of the drawing under the
			// finger, and the browser would click it. The library prevents that only
			// on the panes, not on the scales.
			const handleTouchEnd = (event: TouchEvent) => {
				if (
					event.cancelable &&
					event.target instanceof HTMLCanvasElement &&
					editor.tookClick()
				) {
					event.preventDefault();
				}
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
			element.addEventListener("touchend", handleTouchEnd, { passive: false });
			window.addEventListener("pointerdown", handleSecondFinger);
			window.addEventListener("pointermove", handleMove);
			window.addEventListener("pointerup", handleUp);
			window.addEventListener("pointercancel", handleCancel);
			window.addEventListener("keydown", handleKeyDown);
			const unsubscribe = editor.subscribe(requestUpdate);
			detach = () => {
				element.removeEventListener("pointerdown", handleDown);
				element.removeEventListener("touchend", handleTouchEnd);
				window.removeEventListener("pointerdown", handleSecondFinger);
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
		priceAxisViews: () => priceAxisViews,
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
		timeAxisViews: () => timeAxisViews,
		updateAllViews() {
			const current = viewport();
			scene = current && editor.scene(current);
			priceAxisViews = [];
			timeAxisViews = [];
			if (host === null || current === null || scene === null) {
				panelAnchor.set(null);
				return;
			}
			priceAxisViews = scene.drawings.flatMap(({ axisPrices, drawing }) =>
				axisPrices
					// Making room for each other, labels outside the pane would move
					// into it, next to other prices.
					.filter(({ y }) => y >= 0 && y <= current.pane.height)
					.map(({ price, y }) => ({
						backColor: () => drawingColors[drawing.color],
						coordinate: () => y,
						text: () => current.formatPrice(price),
						textColor: () => drawingTextColor(drawing.color),
					})),
			);
			const { crosshair } = scene;
			if (crosshair !== null) {
				const { horzLine, vertLine } = host.chart.options().crosshair;
				const { place, point } = crosshair;
				priceAxisViews.push({
					backColor: () => horzLine.labelBackgroundColor,
					// Over the other labels, which do not make room for it.
					coordinate: () => Number.MIN_SAFE_INTEGER,
					fixedCoordinate: () => place.y,
					text: () => current.formatPrice(point.price),
					textColor: () => textColorOn(horzLine.labelBackgroundColor),
				});
				timeAxisViews = [
					{
						backColor: () => vertLine.labelBackgroundColor,
						coordinate: () => place.x,
						text: () => formatChartTime(point.time, current.interval),
						textColor: () => textColorOn(vertLine.labelBackgroundColor),
					},
				];
			}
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

// Looks like the crosshair of the chart.
function drawCrosshair(
	context: CanvasRenderingContext2D,
	{ x, y }: ScreenPoint,
	{ horzLine, vertLine }: CrosshairOptions,
	{ height, width }: ScreenSize,
) {
	context.lineCap = "butt";
	for (const { line, options } of [
		{
			line: { from: { x: 0, y }, to: { x: width, y } },
			options: horzLine,
		},
		{
			line: { from: { x, y: 0 }, to: { x, y: height } },
			options: vertLine,
		},
	]) {
		const dash = crosshairDash * options.width;
		context.strokeStyle = options.color;
		context.lineWidth = options.width;
		context.setLineDash([dash, dash]);
		context.beginPath();
		context.moveTo(line.from.x, line.from.y);
		context.lineTo(line.to.x, line.to.y);
		context.stroke();
	}
	context.setLineDash([]);
}

function drawLabel(
	context: CanvasRenderingContext2D,
	label: DrawingLabel,
	color: ChartDrawingColor,
	fontSize: number,
) {
	const { point, side, text } = label;
	const { height, top } = labelExtent(label, fontSize);
	context.fillStyle = drawingColors[color];
	context.textBaseline = "middle";
	if (side === "above-left") {
		context.textAlign = "right";
		context.fillText(text, point.x - drawingLabelPadding, top + height / 2);
		return;
	}
	const width = context.measureText(text).width + 2 * drawingLabelPadding;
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
	context.fillText(text, point.x, top + height / 2);
}
