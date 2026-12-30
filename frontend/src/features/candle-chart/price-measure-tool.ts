import type {
	IPrimitivePaneRenderer,
	IPrimitivePaneView,
	ISeriesPrimitive,
	MouseEventHandler,
	SeriesAttachedParameter,
	Time,
} from "lightweight-charts";

import {
	priceMeasureColors,
	priceMeasureLabelColor,
	priceMeasureLabelGap,
	priceMeasureLabelPadding,
} from "@/features/candle-chart/config";
import type {
	PriceMeasure,
	PriceMeasurePoint,
} from "@/features/candle-chart/types";
import {
	formatPriceMeasure,
	isChartCandle,
	nearestCandlePrice,
} from "@/features/candle-chart/utils";

interface PriceMeasureToolOptions {
	// Called when the tool disarms itself: a measurement placed with it is done
	// or cleared.
	onDisarm(): void;
	// Called when a measurement starts to follow the pointer, and when it no
	// longer does.
	onMeasuringChange(measuring: boolean): void;
	// Whether another tool took the click just made.
	isClickTaken(): boolean;
}

export interface PriceMeasureTool extends ISeriesPrimitive<Time> {
	// The chart does not detach series primitives when it removes the series,
	// so the owner calls detached then to remove the event listeners.
	detached(): void;
	setArmed(armed: boolean): void;
	// Drops the measurement that follows the pointer.
	cancel(): void;
}

// Where a finger touched the chart and where the crosshair was then.
interface CrosshairDrag {
	clientX: number;
	clientY: number;
	x: number;
	y: number;
}

interface MeasureBox {
	left: number;
	top: number;
	width: number;
	height: number;
	up: boolean;
	text: string;
	font: string;
	fontSize: number;
	paneWidth: number;
	paneHeight: number;
}

// Measures the change between two prices of the candles of the series it is
// attached to. A Shift-click places the first point where it clicks; the end
// follows the mouse and the next click places it. While the tool is armed, a
// crosshair shows the point instead: the mouse moves it, or a finger dragged
// anywhere on the chart moves it by the finger's movement, and a click or tap
// places a point at the crosshair. The following click or tap, or Escape,
// clears the measurement. Points snap to the open, high, low or close of a
// candle.
export function createPriceMeasureTool({
	isClickTaken,
	onDisarm,
	onMeasuringChange,
}: PriceMeasureToolOptions): PriceMeasureTool {
	let host: SeriesAttachedParameter<Time> | null = null;
	let measure: PriceMeasure | null = null;
	let armed = false;
	// The point of the crosshair while the tool is armed.
	let cursor: PriceMeasurePoint | null = null;
	let drag: CrosshairDrag | null = null;
	let box: MeasureBox | null = null;
	let detach: (() => void) | null = null;

	const renderer: IPrimitivePaneRenderer = {
		draw: (target) =>
			target.useMediaCoordinateSpace(({ context }) => {
				if (box === null) return;
				const colors = priceMeasureColors[box.up ? "up" : "down"];
				context.fillStyle = colors.area;
				context.fillRect(box.left, box.top, box.width, box.height);
				context.font = box.font;
				const padding = priceMeasureLabelPadding;
				const labelWidth = context.measureText(box.text).width + 2 * padding;
				const labelHeight = box.fontSize + 2 * padding;
				// Centered over a rise and under a fall, inside the pane.
				const labelLeft = clamp(
					box.left + (box.width - labelWidth) / 2,
					box.paneWidth - labelWidth,
				);
				const labelTop = clamp(
					box.up
						? box.top - labelHeight - priceMeasureLabelGap
						: box.top + box.height + priceMeasureLabelGap,
					box.paneHeight - labelHeight,
				);
				context.fillStyle = colors.label;
				context.fillRect(labelLeft, labelTop, labelWidth, labelHeight);
				context.fillStyle = priceMeasureLabelColor;
				context.textBaseline = "middle";
				context.fillText(
					box.text,
					labelLeft + padding,
					labelTop + labelHeight / 2,
				);
			}),
	};
	const view: IPrimitivePaneView = {
		renderer: () => renderer,
		zOrder: () => "top",
	};

	const isMeasuring = () => measure !== null && !measure.done;
	const show = (next: PriceMeasure | null) => {
		const wasMeasuring = isMeasuring();
		measure = next;
		if (isMeasuring() !== wasMeasuring) onMeasuringChange(!wasMeasuring);
		host?.requestUpdate();
	};
	// The price of the candle nearest to a point of the candle pane.
	const pointAt = (x: number, y: number): PriceMeasurePoint | null => {
		if (host === null) return null;
		const logical = host.chart.timeScale().coordinateToLogical(x);
		const price = host.series.coordinateToPrice(y);
		if (logical === null || price === null) return null;
		const candle = host.series.dataByIndex(Math.round(logical));
		return isChartCandle(candle)
			? { price: nearestCandlePrice(candle, price), time: candle.time }
			: null;
	};
	const moveEnd = (to: PriceMeasurePoint) => {
		if (measure !== null && !measure.done) show({ ...measure, to });
	};
	// Moves the crosshair of the armed tool, which the chart shows only for
	// the mouse.
	const moveCursor = (point: PriceMeasurePoint) => {
		cursor = point;
		host?.chart.setCrosshairPosition(point.price, point.time, host.series);
		moveEnd(point);
	};
	const cancel = () => {
		if (isMeasuring()) show(null);
	};
	const setArmed = (next: boolean) => {
		if (next === armed) return;
		armed = next;
		cursor = null;
		drag = null;
		if (host === null) return;
		if (!armed) {
			host.chart.clearCrosshairPosition();
			cancel();
			return;
		}
		const at = pointAt(
			host.chart.timeScale().width() / 2,
			host.chart.paneSize(0).height / 2,
		);
		if (at !== null) moveCursor(at);
	};
	const disarm = () => {
		if (!armed) return;
		setArmed(false);
		onDisarm();
	};

	return {
		attached(parameter) {
			host = parameter;
			const { chart, series } = parameter;
			const timeScale = chart.timeScale();

			const handleClick: MouseEventHandler<Time> = ({
				paneIndex,
				point,
				sourceEvent,
			}) => {
				const clicked =
					point !== undefined && paneIndex === 0
						? pointAt(point.x, point.y)
						: null;
				const at = armed ? cursor : clicked;
				if (measure !== null && !measure.done) {
					show({ ...measure, done: true, to: at ?? measure.to });
					disarm();
					return;
				}
				const starts =
					armed || (sourceEvent?.shiftKey === true && !isClickTaken());
				show(starts && at !== null ? { done: false, from: at, to: at } : null);
			};
			const handleCrosshairMove: MouseEventHandler<Time> = ({
				paneIndex,
				point,
			}) => {
				if (point === undefined || paneIndex !== 0) return;
				const at = pointAt(point.x, point.y);
				if (at === null) return;
				if (armed) cursor = at;
				moveEnd(at);
			};
			const element = chart.chartElement();
			const handleTouchStart = (event: TouchEvent) => {
				const touch = event.touches[0];
				drag = null;
				if (!armed || cursor === null || touch === undefined) return;
				const x = timeScale.timeToCoordinate(cursor.time);
				const y = series.priceToCoordinate(cursor.price);
				if (x === null || y === null) return;
				drag = { clientX: touch.clientX, clientY: touch.clientY, x, y };
			};
			// The chart neither scrolls nor moves its crosshair while the tool is
			// armed, so the page must not scroll either.
			const handleTouchMove = (event: TouchEvent) => {
				if (!armed) return;
				event.preventDefault();
				const touch = event.touches[0];
				if (drag === null || touch === undefined) return;
				const at = pointAt(
					drag.x + touch.clientX - drag.clientX,
					drag.y + touch.clientY - drag.clientY,
				);
				if (at !== null) moveCursor(at);
			};
			const handleKeyDown = (event: KeyboardEvent) => {
				if (event.key !== "Escape") return;
				show(null);
				disarm();
			};

			chart.subscribeClick(handleClick);
			chart.subscribeCrosshairMove(handleCrosshairMove);
			element.addEventListener("touchstart", handleTouchStart, {
				passive: true,
			});
			element.addEventListener("touchmove", handleTouchMove, {
				passive: false,
			});
			window.addEventListener("keydown", handleKeyDown);
			detach = () => {
				chart.unsubscribeClick(handleClick);
				chart.unsubscribeCrosshairMove(handleCrosshairMove);
				element.removeEventListener("touchstart", handleTouchStart);
				element.removeEventListener("touchmove", handleTouchMove);
				window.removeEventListener("keydown", handleKeyDown);
			};
		},
		cancel,
		detached() {
			detach?.();
			detach = null;
			host = null;
			cancel();
		},
		paneViews: () => [view],
		setArmed,
		updateAllViews() {
			box = null;
			if (host === null || measure === null) return;
			const { chart, series } = host;
			const timeScale = chart.timeScale();
			const { from, to } = measure;
			const fromX = timeScale.timeToCoordinate(from.time);
			const toX = timeScale.timeToCoordinate(to.time);
			const fromY = series.priceToCoordinate(from.price);
			const toY = series.priceToCoordinate(to.price);
			const fromIndex = timeScale.timeToIndex(from.time);
			const toIndex = timeScale.timeToIndex(to.time);
			if (
				fromX === null ||
				toX === null ||
				fromY === null ||
				toY === null ||
				fromIndex === null ||
				toIndex === null
			) {
				return;
			}
			const { fontFamily, fontSize } = chart.options().layout;
			const pane = chart.paneSize(0);
			box = {
				font: `${fontSize}px ${fontFamily}`,
				fontSize,
				height: Math.abs(toY - fromY),
				left: Math.min(fromX, toX),
				paneHeight: pane.height,
				paneWidth: pane.width,
				text: formatPriceMeasure(
					from.price,
					to.price,
					Math.abs(toIndex - fromIndex),
				),
				top: Math.min(fromY, toY),
				up: to.price >= from.price,
				width: Math.abs(toX - fromX),
			};
		},
	};
}

// Keeps a coordinate between zero and the largest one that fits.
function clamp(value: number, max: number): number {
	return Math.max(0, Math.min(value, max));
}
