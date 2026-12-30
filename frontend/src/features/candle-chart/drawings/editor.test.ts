import { describe, expect, it } from "vitest";

import type {
	CandleInterval,
	ChartDrawing,
	ChartDrawingKind,
} from "@/api/generated/models";
import { seriesItems } from "@/components/lightweight-chart";
import { createDrawingEditor } from "@/features/candle-chart/drawings/editor";
import { drawingCommand } from "@/features/candle-chart/drawings/shortcuts";
import type {
	DrawingCommand,
	DrawingViewport,
	ScreenPoint,
} from "@/features/candle-chart/drawings/types";
import { withToggledInterval } from "@/features/candle-chart/drawings/utils";
import { labelExtent } from "@/features/candle-chart/drawings/viewport";
import { chartIntervals } from "@/features/candle-chart/intervals";
import { toUtcTimestamp } from "@/features/candle-chart/utils";
import { createDrawingHistory } from "@/features/chart-drawings/drawing-history";
import {
	createDrawingQueue,
	withPendingWrites,
} from "@/features/chart-drawings/drawing-queue";

// Daily candles 10 pixels apart with their centers at 5, 15, 25…; a pixel is
// a price of one, from 200 at the top. Their prices are out of reach of the
// snap unless a test goes there.
const day = (date: number) => new Date(Date.UTC(2026, 2, date)).toISOString();
const viewport: DrawingViewport = {
	fontSize: 12,
	interval: "1d",
	pane: { height: 200, width: 300 },
	positionToX: (position) => position * 10 + 5,
	priceToY: (price) => 200 - price,
	slots: seriesItems(
		Array.from({ length: 20 }, (_, index) => ({
			close: 11,
			high: 12,
			low: 9,
			open: 10,
			time: toUtcTimestamp(day(index + 1)),
		})),
	),
	xToPosition: (x) => Math.floor(x / 10),
	yToPrice: (y) => 200 - y,
};

const at = (x: number, y: number): ScreenPoint => ({ x, y });

function drawing(
	id: string,
	kind: ChartDrawingKind,
	points: [date: number, price: number][],
): ChartDrawing {
	return {
		color: "blue",
		id,
		intervals: chartIntervals,
		kind,
		points: points.map(([date, price]) => ({ price, time: day(date) })),
		width: 2,
	};
}

// An editor over drawings whose changes stay on their way to the server.
function setUp(saved: ChartDrawing[] = [], editable = true) {
	const editor = createDrawingEditor();
	const queue = createDrawingQueue({
		onEmpty() {},
		remove: () => new Promise(() => {}),
		save: () => new Promise(() => {}),
	});
	const history = createDrawingHistory(queue);
	let locked = false;
	let current = viewport;
	const items = () => withPendingWrites(saved, queue.getPending());
	const sync = () =>
		editor.setInput({
			drawings: {
				history,
				items: items(),
				loaded: true,
				locked,
				setLocked() {},
			},
			editable,
			interval: current.interval,
		});
	queue.subscribe(sync);
	sync();
	return {
		click(point: ScreenPoint, shiftKey = false) {
			editor.press(point, current, shiftKey);
			editor.release(point, current);
		},
		drag(from: ScreenPoint, to: ScreenPoint) {
			editor.press(from, viewport, false);
			editor.move(to, viewport);
			editor.release(to, viewport);
		},
		editor,
		items,
		lock(closed = true) {
			locked = closed;
			sync();
		},
		run: (command: DrawingCommand) => editor.run(command, current),
		scene: () => editor.scene(current),
		showInterval(interval: CandleInterval) {
			current = { ...viewport, interval };
			sync();
		},
		// What a button of the panel does.
		toggle(interval: CandleInterval) {
			const selected = items().find(
				({ id }) => id === editor.getState().selectedId,
			);
			if (selected === undefined) throw new Error("Nothing is selected");
			editor.change({
				intervals: withToggledInterval(selected.intervals, interval),
			});
		},
		writes: () => queue.getPending().length,
	};
}

const segment = drawing("segment", "segment", [
	[1, 100],
	[11, 100],
]);
// Its lines meet far right of the pane.
const pattern = drawing("pattern", "triangle_pattern", [
	[1, 20],
	[3, 190],
	[6, 30],
	[9, 180],
]);

describe("drawing", () => {
	it.each<[ChartDrawingKind, number]>([
		["horizontal_line", 1],
		["segment", 2],
		["ray", 2],
		["triangle_pattern", 4],
	])("finishes a %s after %i clicks and selects it", (kind, count) => {
		const { click, editor, items } = setUp();
		editor.selectTool(kind);
		const places = [at(5, 100), at(45, 80), at(85, 120), at(125, 90)].slice(
			0,
			count,
		);
		for (const place of places) {
			expect(items()).toEqual([]);
			click(place);
		}
		const [created] = items();
		expect(created).toMatchObject({
			color: "yellow",
			intervals: ["1h", "1d", "1w", "1M"],
			kind,
			points: [
				{ price: 100, time: day(1) },
				{ price: 120, time: day(5) },
				{ price: 80, time: day(9) },
				{ price: 110, time: day(13) },
			].slice(0, count),
			width: 2,
		});
		expect(editor.getState()).toEqual({
			grab: null,
			selectedId: created?.id,
			tool: null,
		});
	});

	it("shows the triangle of a pattern with the fourth point", () => {
		const { click, editor } = setUp();
		const preview = () => editor.scene(viewport).drawings.at(-1);
		editor.selectTool("triangle_pattern");
		click(at(5, 20));
		click(at(45, 160));
		editor.move(at(85, 40), viewport);
		expect(preview()).toMatchObject({ area: null, dashedLines: [] });
		expect(preview()?.labels.map(({ text }) => text)).toEqual(["A", "B", "C"]);
		click(at(85, 40));
		editor.move(at(125, 150), viewport);
		expect(preview()?.area).toHaveLength(3);
	});

	it("snaps to a price of the candle close to the pointer", () => {
		const { click, editor, items } = setUp();
		editor.selectTool("segment");
		click(at(5, 180));
		click(at(15, 179));
		expect(items()[0]?.points.map(({ price }) => price)).toEqual([12, 21]);
	});

	it("places points right of the last candle but not outside the pane", () => {
		const { click, editor, items } = setUp();
		editor.selectTool("horizontal_line");
		click(at(100, 250));
		expect(items()).toEqual([]);
		click(at(245, 100));
		expect(items()[0]?.points[0]?.time).toBe(day(25));
	});

	it("lets the chart scroll without placing a point", () => {
		const { drag, editor, items } = setUp();
		editor.selectTool("horizontal_line");
		drag(at(50, 100), at(54, 101));
		expect(items()).toEqual([]);
		expect(editor.getState()).toMatchObject({
			grab: null,
			tool: "horizontal_line",
		});
	});

	it("claims the clicks that placed the points", () => {
		const { click, editor } = setUp();
		editor.selectTool("horizontal_line");
		click(at(5, 100), true);
		expect(editor.tookClick()).toBe(true);
		click(at(5, 20), true);
		expect(editor.tookClick()).toBe(false);
		expect(editor.tookDoubleClick()).toBe(true);
		click(at(5, 20));
		expect(editor.tookDoubleClick()).toBe(false);
	});

	it("is cancelled by Escape, and its points by an undo", () => {
		const { click, editor, items, run } = setUp([segment]);
		editor.selectTool("segment");
		click(at(5, 20));
		run("undo");
		click(at(5, 30));
		expect(items()).toEqual([segment]);
		run("cancel");
		expect(editor.getState().tool).toBeNull();
		expect(editor.scene(viewport).drawings).toHaveLength(1);
	});
});

describe("selection", () => {
	it("follows clicks on lines and areas, and Escape", () => {
		const { click, editor, run } = setUp([pattern, segment]);
		click(at(55, 104));
		expect(editor.getState().selectedId).toBe("segment");
		click(at(105, 130));
		expect(editor.getState().selectedId).toBe("pattern");
		click(at(290, 10));
		expect(editor.getState().selectedId).toBeNull();
		click(at(55, 100));
		run("cancel");
		expect(editor.getState().selectedId).toBeNull();
	});

	it("has a place that holds the labels", () => {
		const { click, editor } = setUp([
			drawing("pattern", "triangle_pattern", [
				[1, 60],
				[3, 140],
				[6, 65],
				[9, 135],
			]),
		]);
		click(at(5, 140));
		const { drawings, selection } = editor.scene(viewport);
		const extents = (drawings[0]?.labels ?? []).map((label) =>
			labelExtent(label, viewport.fontSize),
		);
		const top = Math.min(...extents.map((extent) => extent.top));
		const bottom = Math.max(
			...extents.map((extent) => extent.top + extent.height),
		);
		expect(selection).toMatchObject({ height: bottom - top, top });
	});

	it("tells the presses for the drawings from the others", () => {
		const { editor } = setUp([segment]);
		expect(editor.press(at(55, 100), viewport, false)).toBe(true);
		expect(editor.press(at(55, 20), viewport, false)).toBe(false);
		editor.selectTool("segment");
		expect(editor.press(at(55, 20), viewport, false)).toBe(true);
	});

	it("leaves the clicks of the ruler alone", () => {
		const { click, editor } = setUp([segment]);
		click(at(55, 100), true);
		editor.setMeasuring(true);
		click(at(55, 100));
		editor.setMeasuring(false);
		editor.selectTool("measure");
		click(at(55, 100));
		expect(editor.getState().selectedId).toBeNull();
	});
});

describe("dragging", () => {
	it("moves the whole drawing by candles in one step", () => {
		const { drag, editor, items, run, writes } = setUp([segment]);
		drag(at(55, 100), at(75, 80));
		expect(items()[0]?.points).toEqual([
			{ price: 120, time: day(3) },
			{ price: 120, time: day(13) },
		]);
		expect(editor.getState()).toMatchObject({
			grab: null,
			selectedId: "segment",
		});
		expect(writes()).toBe(1);
		run("undo");
		expect(items()).toEqual([segment]);
	});

	it("moves a point of the selected drawing", () => {
		const { click, editor, items } = setUp([segment]);
		click(at(55, 100));
		editor.press(at(105, 100), viewport, false);
		editor.move(at(125, 60), viewport);
		expect(editor.getState().grab).toBe("point");
		editor.release(at(125, 60), viewport);
		expect(items()[0]?.points).toEqual([
			segment.points[0],
			{ price: 140, time: day(13) },
		]);
	});

	it("keeps the exact time of a point that stays on its candle", () => {
		const time = "2026-03-11T07:30:00Z";
		const exact = {
			...segment,
			points: [
				{ price: 100, time: day(1) },
				{ price: 100, time },
			],
		};
		const { click, drag, items } = setUp([exact]);
		click(at(55, 100));
		drag(at(105, 100), at(107, 60));
		expect(items()[0]?.points[1]).toEqual({ price: 140, time });
	});

	it("holds the chart only while a drawing is held", () => {
		const { editor, items } = setUp([segment]);
		editor.press(at(55, 100), viewport, false);
		expect(editor.getState().grab).toBe("held");
		editor.move(at(75, 80), viewport);
		expect(editor.getState().grab).toBe("drawing");
		editor.cancelPress();
		expect(editor.getState().grab).toBeNull();
		expect(items()).toEqual([segment]);
	});

	it("moves a pattern by its area only once it is selected", () => {
		const { click, drag, items } = setUp([pattern]);
		drag(at(105, 120), at(125, 120));
		expect(items()).toEqual([pattern]);
		click(at(105, 120));
		drag(at(105, 120), at(125, 120));
		expect(items()[0]?.points[0]?.time).toBe(day(3));
	});

	it("moves a pattern by a side of its triangle right of the points", () => {
		const { drag, editor, items } = setUp([pattern]);
		drag(at(205, 140), at(225, 140));
		expect(items()[0]?.points[3]).toEqual({ price: 180, time: day(11) });
		expect(editor.scene(viewport).selection).toMatchObject({
			left: 25,
			width: 275,
		});
	});

	it("keeps the drawing in hand when the saved ones are loaded again", () => {
		const { editor } = setUp([segment]);
		editor.press(at(55, 100), viewport, false);
		editor.move(at(55, 60), viewport);
		editor.setInput({
			drawings: {
				history: { commit() {}, redo() {}, undo() {} },
				items: [{ ...segment }],
				loaded: true,
				locked: false,
				setLocked() {},
			},
			editable: true,
			interval: "1d",
		});
		expect(editor.scene(viewport).drawings[0]?.points[0]?.y).toBe(60);
	});
});

describe("locked drawings", () => {
	it("can be selected and restyled, but not moved or deleted", () => {
		const { click, drag, editor, items, lock, run } = setUp([segment]);
		lock();
		click(at(55, 100));
		expect(editor.getState().selectedId).toBe("segment");
		expect(editor.scene(viewport).handles).toBeNull();
		editor.press(at(55, 100), viewport, false);
		expect(editor.getState().grab).toBeNull();
		editor.cancelPress();
		drag(at(55, 100), at(75, 80));
		drag(at(105, 100), at(125, 60));
		run("remove");
		editor.remove();
		expect(items()).toEqual([segment]);
		editor.change({ color: "red", width: 4 });
		expect(items()).toEqual([{ ...segment, color: "red", width: 4 }]);
		lock(false);
		expect(editor.scene(viewport).handles).not.toBeNull();
		run("remove");
		expect(items()).toEqual([]);
	});

	it("can be drawn, pasted, undone and redone", () => {
		const { click, drag, editor, items, lock, run } = setUp();
		lock();
		editor.selectTool("horizontal_line");
		click(at(5, 100));
		const [created] = items();
		expect(created).toBeDefined();
		drag(at(55, 100), at(55, 60));
		expect(items()).toEqual([created]);
		run("copy");
		run("paste");
		expect(items()).toHaveLength(2);
		run("undo");
		run("undo");
		expect(items()).toEqual([]);
		run("redo");
		expect(items()).toEqual([created]);
	});

	it("leave the hand when the lock closes", () => {
		const { editor, items, lock } = setUp([segment]);
		editor.press(at(55, 100), viewport, false);
		editor.move(at(75, 80), viewport);
		lock();
		editor.release(at(75, 80), viewport);
		expect(editor.getState().grab).toBeNull();
		expect(items()).toEqual([segment]);
	});
});

describe("intervals of a drawing", () => {
	it("are switched in chart order, undone and redone, also when locked", () => {
		const { click, items, lock, run, toggle } = setUp([segment]);
		const intervals = () => items()[0]?.intervals;
		lock();
		click(at(55, 100));
		toggle("1h");
		toggle("1w");
		expect(intervals()).toEqual(["1d", "1M"]);
		toggle("1h");
		expect(intervals()).toEqual(["1h", "1d", "1M"]);
		run("undo");
		expect(intervals()).toEqual(["1d", "1M"]);
		run("redo");
		expect(intervals()).toEqual(["1h", "1d", "1M"]);
	});

	it("keep the last one without saving", () => {
		const daily: ChartDrawing = { ...segment, intervals: ["1d"] };
		const { click, items, toggle, writes } = setUp([daily]);
		click(at(55, 100));
		toggle("1d");
		expect(items()).toEqual([daily]);
		expect(writes()).toBe(0);
	});

	it("hide the drawing but keep it selected in its place", () => {
		const { click, editor, scene, toggle } = setUp([segment]);
		click(at(55, 100));
		const { selection } = scene();
		expect(selection).not.toBeNull();
		toggle("1d");
		expect(editor.getState().selectedId).toBe("segment");
		expect(scene()).toEqual({ drawings: [], handles: null, selection });
		toggle("1d");
		expect(scene().drawings).toHaveLength(1);
		expect(scene().handles).not.toBeNull();
		toggle("1d");
		click(at(55, 20));
		expect(editor.getState().selectedId).toBeNull();
	});

	it("keep a hidden drawing away from the pointer", () => {
		const hidden: ChartDrawing = { ...segment, intervals: ["1h", "1w"] };
		const { click, drag, editor, items } = setUp([hidden]);
		click(at(55, 100));
		expect(editor.getState().selectedId).toBeNull();
		drag(at(55, 100), at(75, 80));
		expect(items()).toEqual([hidden]);
	});

	it("end the selection on a chart interval without the drawing", () => {
		const { click, editor, showInterval, toggle } = setUp([segment]);
		click(at(55, 100));
		toggle("1w");
		showInterval("1h");
		expect(editor.getState().selectedId).toBe("segment");
		showInterval("1w");
		expect(editor.getState().selectedId).toBeNull();
	});

	it("end the selection of an undone drawing with the chart interval", () => {
		const daily: ChartDrawing = { ...segment, intervals: ["1d"] };
		const { click, editor, items, run, scene, showInterval } = setUp([daily]);
		click(at(55, 100));
		run("copy");
		run("paste");
		const pastedId = items()[1]?.id;
		run("undo");
		run("redo");
		expect(editor.getState().selectedId).toBe(pastedId);
		run("undo");
		showInterval("1w");
		run("redo");
		expect(items()).toHaveLength(2);
		expect(editor.getState().selectedId).toBeNull();
		expect(scene().selection).toBeNull();
	});

	it("are copied, with the chart interval added to each copy", () => {
		const { click, items, run, scene, showInterval, toggle } = setUp([segment]);
		click(at(55, 100));
		toggle("1h");
		toggle("1w");
		run("copy");
		showInterval("1w");
		run("paste");
		expect(scene().drawings).toHaveLength(1);
		showInterval("1h");
		run("paste");
		expect(items().map(({ intervals }) => intervals)).toEqual([
			["1d", "1M"],
			["1d", "1w", "1M"],
			["1h", "1d", "1M"],
		]);
	});
});

describe("commands", () => {
	it("deletes, and brings the same drawing back", () => {
		const { click, items, run } = setUp([segment]);
		click(at(55, 100));
		run("remove");
		expect(items()).toEqual([]);
		run("undo");
		expect(items()).toEqual([segment]);
		run("redo");
		expect(items()).toEqual([]);
	});

	it("pastes copies, each further from the original", () => {
		const { click, editor, items, run } = setUp([segment]);
		expect(run("paste")).toBe(false);
		click(at(55, 100));
		run("copy");
		run("paste");
		run("paste");
		const [, first, second] = items();
		expect(first).toMatchObject({
			points: [
				{ price: 80, time: day(3) },
				{ price: 80, time: day(13) },
			],
		});
		expect(second?.points[0]).toEqual({ price: 60, time: day(5) });
		expect(new Set(items().map(({ id }) => id)).size).toBe(3);
		expect(editor.getState().selectedId).toBe(second?.id);
	});

	it("does nothing on a chart that only shows drawings", () => {
		const { click, drag, editor, items, run } = setUp([segment], false);
		drag(at(55, 100), at(75, 80));
		click(at(55, 100));
		run("remove");
		run("undo");
		expect(items()).toEqual([segment]);
		expect(editor.getState().selectedId).toBeNull();
		expect(editor.scene(viewport)).toMatchObject({
			drawings: [{ drawing: segment }],
			handles: null,
		});
	});

	it("goes by the physical key of a combination", () => {
		const press = {
			altKey: false,
			code: "KeyZ",
			ctrlKey: false,
			key: "я",
			metaKey: true,
			shiftKey: false,
		};
		expect(drawingCommand(press)).toBe("undo");
		expect(drawingCommand({ ...press, shiftKey: true })).toBe("redo");
		expect(drawingCommand({ ...press, metaKey: false })).toBeNull();
	});
});
