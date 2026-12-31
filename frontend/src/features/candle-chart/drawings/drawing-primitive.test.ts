import {
	type SeriesAttachedParameter,
	type Time,
	TrackingModeExitMode,
} from "lightweight-charts";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { ChartDrawing } from "@/api/generated/models";
import { seriesItems } from "@/components/lightweight-chart";
import { createDrawingPrimitive } from "@/features/candle-chart/drawings/drawing-primitive";
import { createDrawingEditor } from "@/features/candle-chart/drawings/editor";
import { createPanelAnchorStore } from "@/features/candle-chart/drawings/panel-anchor-store";
import { chartIntervals } from "@/features/candle-chart/intervals";
import { toUtcTimestamp } from "@/features/candle-chart/utils";

class Canvas extends EventTarget {
	getBoundingClientRect = () => ({ left: 0, top: 0 });
}

beforeEach(() => {
	vi.stubGlobal("window", new EventTarget());
	vi.stubGlobal("HTMLCanvasElement", Canvas);
	vi.stubGlobal("getSelection", () => null);
});
afterEach(() => {
	vi.unstubAllGlobals();
});

const day = (date: number) => new Date(Date.UTC(2026, 2, date)).toISOString();
const segment: ChartDrawing = {
	color: "blue",
	extended: true,
	id: "segment",
	intervals: chartIntervals,
	kind: "segment",
	points: [
		{ price: 100, time: day(1) },
		{ price: 100, time: day(11) },
	],
	width: 2,
};

// Daily candles 10 pixels apart on a pane 300 pixels wide, with the price
// scale right of it.
function setUp(items = [segment]) {
	const element = new Canvas();
	let exitMode = TrackingModeExitMode.OnNextTap;
	const chart = {
		applyOptions(options: {
			trackingMode: { exitMode: TrackingModeExitMode };
		}) {
			({ exitMode } = options.trackingMode);
		},
		chartElement: () => element,
		options: () => ({ layout: { fontSize: 12 }, trackingMode: { exitMode } }),
		paneSize: () => ({ height: 200, width: 300 }),
		priceScale: () => ({ width: () => 0 }),
		timeScale: () => ({
			coordinateToLogical: (x: number) => Math.floor(x / 10),
			logicalToCoordinate: (position: number) => position * 10 + 5,
		}),
	};
	const series = {
		coordinateToPrice: (y: number) => 200 - y,
		priceFormatter: () => ({ format: String }),
		priceToCoordinate: (price: number) => 200 - price,
	};
	const editor = createDrawingEditor();
	editor.setInput({
		drawings: {
			canRedo: false,
			canUndo: false,
			history: { commit() {}, redo() {}, undo() {} },
			items,
			loaded: true,
			locked: false,
			setLocked() {},
		},
		editable: true,
		interval: "1d",
	});
	const primitive = createDrawingPrimitive(editor, createPanelAnchorStore());
	primitive.setCandles({
		interval: "1d",
		slots: seriesItems([{ time: toUtcTimestamp(day(1)) }]),
	});
	primitive.attached?.({
		chart,
		requestUpdate() {},
		series,
	} as unknown as SeriesAttachedParameter<Time>);
	const pointer = (type: string, clientX: number, clientY: number) =>
		Object.assign(new Event(type), {
			button: 0,
			clientX,
			clientY,
			ctrlKey: false,
			isPrimary: true,
			pointerId: 1,
			pointerType: "touch",
		});
	return {
		editor,
		exitMode: () => exitMode,
		primitive,
		// Returns whether the browser makes a click of the tap.
		tap(x: number, y: number) {
			element.dispatchEvent(pointer("pointerdown", x, y));
			window.dispatchEvent(pointer("pointerup", x, y));
			return element.dispatchEvent(new Event("touchend", { cancelable: true }));
		},
	};
}

it("makes no click of a tap that ends an aim on a scale", () => {
	const { editor, tap } = setUp();
	tap(105, 100);
	expect(editor.getState().grab).toBe("aim");
	expect(tap(320, 100)).toBe(false);
	expect(editor.getState()).toMatchObject({
		grab: null,
		selectedId: "segment",
	});
	expect(tap(320, 100)).toBe(true);
});

it("leaves the taps of the ruler and of a detached chart alone", () => {
	const { editor, primitive, tap } = setUp();
	editor.selectTool("ray");
	expect(tap(200, 20)).toBe(false);
	editor.selectTool("measure");
	expect(tap(200, 20)).toBe(true);
	editor.selectTool("ray");
	tap(200, 20);
	primitive.detached();
	expect(tap(200, 20)).toBe(true);
});

it("ends the library's crosshair with the press that starts an aim", () => {
	const { editor, exitMode, tap } = setUp();
	tap(105, 100);
	expect(editor.getState().grab).toBe("aim");
	expect(exitMode()).toBe(TrackingModeExitMode.OnTouchEnd);
});

it("keeps the library's crosshair after a press that only selects", () => {
	const { editor, exitMode, tap } = setUp();
	tap(55, 100);
	expect(editor.getState().selectedId).toBe("segment");
	expect(exitMode()).toBe(TrackingModeExitMode.OnNextTap);
});

it("labels on the price axis only the prices inside the pane", () => {
	const lineAt = (price: number): ChartDrawing => ({
		...segment,
		id: `line ${price}`,
		kind: "horizontal_line",
		points: [{ price, time: day(1) }],
	});
	const { primitive } = setUp([lineAt(210), lineAt(150), lineAt(-10)]);
	primitive.updateAllViews?.();
	expect(primitive.priceAxisViews?.().map((view) => view.text())).toEqual([
		"150",
	]);
});
