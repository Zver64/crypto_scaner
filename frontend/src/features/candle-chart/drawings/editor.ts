import equal from "fast-deep-equal";

import type {
	CandleInterval,
	ChartDrawing,
	ChartDrawingKind,
	ChartDrawingPoint,
} from "@/api/generated/models";
import {
	drawingDragDistance,
	newDrawingSettings,
} from "@/features/candle-chart/drawings/config";
import {
	clampToPane,
	insidePane,
} from "@/features/candle-chart/drawings/geometry";
import { drawingKinds } from "@/features/candle-chart/drawings/kinds";
import type {
	ChartDrawings,
	ChartTool,
	DrawingCommand,
	DrawingHit,
	DrawingScene,
	DrawingSettings,
	DrawingViewport,
	DrawnDrawing,
	ScreenPoint,
} from "@/features/candle-chart/drawings/types";
import {
	withDrawing,
	withToggledInterval,
} from "@/features/candle-chart/drawings/utils";
import {
	drawingBox,
	drawnDrawing,
	hitDrawing,
	movedDrawing,
	offsetCopy,
	pointAt,
	withMovedPoint,
} from "@/features/candle-chart/drawings/viewport";

export interface DrawingEditorState {
	tool: ChartTool | null;
	selectedId: string | null;
	// A drawing is held by the pointer, and then dragged whole or by a point.
	grab: "held" | "drawing" | "point" | null;
}

interface DrawingEditorInput {
	// Without drawings there is only the ruler.
	drawings?: ChartDrawings;
	editable: boolean;
	// The interval of the chart, null until it is drawn.
	interval: CandleInterval | null;
}

interface Press {
	start: ScreenPoint;
	// The pointer went too far for a click.
	moved: boolean;
	hit: DrawingHit | null;
	// Where a drawing that can be dragged is held.
	anchor: ChartDrawingPoint | null;
}

export interface DrawingEditor {
	getState(): DrawingEditorState;
	// Reports every change of the state and of what is drawn.
	subscribe(listener: () => void): () => void;
	// The drawings to edit, set on every render.
	setInput(input: DrawingEditorInput): void;
	selectTool(tool: ChartTool | null): void;
	// While the ruler measures, clicks belong to it.
	setMeasuring(measuring: boolean): void;
	change(settings: Partial<DrawingSettings>): void;
	remove(): void;
	// Whether the last click was made with a drawing tool, or for a double
	// click, either of its clicks.
	tookClick(): boolean;
	tookDoubleClick(): boolean;
	scene(viewport: DrawingViewport): DrawingScene;
	// With Shift and no drawing tool, a press is for the ruler. Returns whether
	// the press is for the drawings.
	press(at: ScreenPoint, viewport: DrawingViewport, shiftKey: boolean): boolean;
	move(at: ScreenPoint, viewport: DrawingViewport): void;
	release(at: ScreenPoint, viewport: DrawingViewport): void;
	cancelPress(): void;
	// Returns whether the command did something.
	run(command: DrawingCommand, viewport: DrawingViewport): boolean;
}

// The state of the drawing tools of one chart: idle, drawing point by point,
// or holding a drawing. It lives above the chart canvas, so it survives a
// change of the candle interval.
export function createDrawingEditor(): DrawingEditor {
	const listeners = new Set<() => void>();
	let state: DrawingEditorState = { grab: null, selectedId: null, tool: null };
	let input: DrawingEditorInput = { editable: false, interval: null };
	let measuring = false;
	// The placed points of the unfinished drawing and the one that follows the
	// pointer.
	let placed: ChartDrawingPoint[] = [];
	let cursor: ChartDrawingPoint | null = null;
	let press: Press | null = null;
	// The dragged drawing as it is now.
	let dragged: ChartDrawing | null = null;
	let copied: ChartDrawing | null = null;
	// Whether the last two presses were made with a drawing tool.
	let toolPresses = { last: false, previous: false };

	const update = (change: Partial<DrawingEditorState> = {}) => {
		const next = { ...state, ...change };
		if (!equal(state, next)) state = next;
		for (const listener of listeners) listener();
	};
	const items = () => input.drawings?.items ?? [];
	const locked = () => input.drawings?.locked ?? false;
	const drawingKind = (): ChartDrawingKind | null =>
		!input.editable || state.tool === "measure" ? null : state.tool;
	const selected = () =>
		input.editable
			? items().find(({ id }) => id === state.selectedId)
			: undefined;
	// The drawings visible on the interval of the chart. A dragged one stays in
	// hand whatever happens to the saved one.
	const drawn = (viewport: DrawingViewport): DrawnDrawing[] =>
		(dragged === null ? items() : withDrawing(items(), dragged)).flatMap(
			(item) =>
				item.intervals.includes(viewport.interval)
					? (drawnDrawing(viewport, item) ?? [])
					: [],
		);
	const dropUnfinished = () => {
		placed = [];
		cursor = null;
	};
	const cancelPress = () => {
		if (press === null) return;
		press = null;
		dragged = null;
		update({ grab: null });
	};
	const create = (drawing: ChartDrawing) => {
		dropUnfinished();
		input.drawings?.history.commit({ after: drawing, before: null });
		update({ selectedId: drawing.id, tool: null });
	};
	const place = (kind: ChartDrawingKind, point: ChartDrawingPoint) => {
		placed = [...placed, point];
		if (placed.length < drawingKinds[kind].pointCount) {
			update();
			return;
		}
		create({
			...newDrawingSettings,
			id: crypto.randomUUID(),
			kind,
			points: placed,
		});
	};
	const remove = () => {
		const drawing = selected();
		if (drawing === undefined || locked()) return false;
		input.drawings?.history.commit({ after: null, before: drawing });
		update({ selectedId: null });
		return true;
	};

	return {
		cancelPress,
		change(settings) {
			const before = selected();
			if (before === undefined) return;
			const after = { ...before, ...settings };
			if (equal(before, after)) return;
			input.drawings?.history.commit({ after, before });
		},
		getState: () => state,
		move(at, viewport) {
			const kind = drawingKind();
			if (kind !== null) {
				if (insidePane(at, viewport.pane)) cursor = pointAt(viewport, at);
				else if (placed.length === 0) cursor = null;
				update();
			}
			if (press === null) return;
			const { anchor, hit, start } = press;
			press.moved ||=
				Math.abs(at.x - start.x) + Math.abs(at.y - start.y) >=
				drawingDragDistance;
			if (!press.moved || hit === null || anchor === null) return;
			const to = clampToPane(at, viewport.pane);
			dragged =
				hit.part.kind === "point"
					? withMovedPoint(viewport, hit.drawing, hit.part.index, to)
					: movedDrawing(viewport, hit.drawing, anchor, to);
			update({
				grab: hit.part.kind === "point" ? "point" : "drawing",
				selectedId: hit.drawing.id,
			});
		},
		press(at, viewport, shiftKey) {
			const kind = drawingKind();
			toolPresses = { last: kind !== null, previous: toolPresses.last };
			cancelPress();
			const forRuler = measuring || shiftKey || state.tool === "measure";
			if (!input.editable || (kind === null && forRuler)) return false;
			const hit =
				kind === null && insidePane(at, viewport.pane)
					? hitDrawing(drawn(viewport), state.selectedId, at)
					: null;
			// The chart scrolls under locked drawings, and under the area of one
			// that is not selected.
			const draggable =
				hit !== null &&
				!locked() &&
				(hit.part.kind !== "area" || hit.drawing.id === state.selectedId);
			const position = draggable ? pointUnder(viewport, at) : null;
			press = { anchor: position, hit, moved: false, start: at };
			if (position !== null) update({ grab: "held" });
			return kind !== null || hit !== null;
		},
		release(at, viewport) {
			if (press === null) return;
			const { hit, moved } = press;
			const after = dragged;
			press = null;
			dragged = null;
			const kind = drawingKind();
			if (kind !== null) {
				const point =
					!moved && insidePane(at, viewport.pane)
						? pointAt(viewport, at)
						: null;
				if (point !== null) place(kind, point);
				return;
			}
			if (hit !== null && after !== null && !equal(hit.drawing, after)) {
				// The saved drawing may have changed while it was in hand.
				const before = items().find(({ id }) => id === after.id) ?? null;
				input.drawings?.history.commit({ after, before });
			}
			update({
				grab: null,
				selectedId: moved ? state.selectedId : (hit?.drawing.id ?? null),
			});
		},
		remove,
		run(command, viewport) {
			if (!input.editable || press !== null) return false;
			switch (command) {
				case "cancel": {
					if (drawingKind() === null) {
						update({ selectedId: null });
					} else {
						dropUnfinished();
						update({ tool: null });
					}
					return false;
				}
				case "copy": {
					const drawing = selected();
					if (drawing === undefined) return false;
					copied = drawing;
					return true;
				}
				case "paste": {
					if (copied === null || placed.length > 0) return false;
					const copy = offsetCopy(viewport, copied, crypto.randomUUID());
					if (copy === null) return false;
					// The next copy goes further, not on top of this one.
					copied = copy;
					const { intervals } = copy;
					create({
						...copy,
						intervals: intervals.includes(viewport.interval)
							? intervals
							: withToggledInterval(intervals, viewport.interval),
					});
					return true;
				}
				case "redo": {
					if (placed.length > 0) return false;
					input.drawings?.history.redo();
					return true;
				}
				case "remove":
					return remove();
				case "undo": {
					if (placed.length > 0) {
						placed = [];
						update();
					} else {
						input.drawings?.history.undo();
					}
					return true;
				}
			}
		},
		scene(viewport) {
			const kind = drawingKind();
			const drawings = drawn(viewport);
			if (kind !== null) {
				const points = cursor === null ? placed : [...placed, cursor];
				const unfinished = drawnDrawing(viewport, {
					...newDrawingSettings,
					id: "",
					kind,
					points,
				});
				return {
					drawings: unfinished ? [...drawings, unfinished] : drawings,
					handles: unfinished && {
						color: newDrawingSettings.color,
						points: unfinished.points,
					},
					selection: null,
				};
			}
			const drawing = selected();
			const current = drawings.find((item) => item.drawing.id === drawing?.id);
			// The panel stays at a drawing that it has hidden on this interval.
			const place =
				current ?? (drawing ? drawnDrawing(viewport, drawing) : null);
			return {
				drawings,
				handles:
					current && !locked()
						? { color: current.drawing.color, points: current.points }
						: null,
				selection: place ? drawingBox(place, viewport) : null,
			};
		},
		selectTool(tool) {
			dropUnfinished();
			cancelPress();
			update({ selectedId: tool === null ? state.selectedId : null, tool });
		},
		setInput(next) {
			const previous = input;
			const wasLocked = locked();
			input = next;
			if (previous.editable && !next.editable) {
				dropUnfinished();
				cancelPress();
			}
			// The lock may close in another tab while a drawing is in hand.
			if (!wasLocked && locked()) cancelPress();
			const { interval } = next;
			if (
				interval !== null &&
				interval !== previous.interval &&
				!selected()?.intervals.includes(interval)
			) {
				// An undone drawing may come back where it is not visible.
				update({ selectedId: null });
			}
			if (
				wasLocked !== locked() ||
				previous.editable !== next.editable ||
				previous.drawings?.items !== next.drawings?.items
			) {
				update();
			}
		},
		setMeasuring(next) {
			measuring = next;
		},
		subscribe(listener) {
			listeners.add(listener);
			return () => {
				listeners.delete(listener);
			};
		},
		tookClick: () => toolPresses.last,
		tookDoubleClick: () => toolPresses.last || toolPresses.previous,
	};
}

// The exact price under the pointer and the time of the candle there.
function pointUnder(
	viewport: DrawingViewport,
	at: ScreenPoint,
): ChartDrawingPoint | null {
	const point = pointAt(viewport, at);
	const price = viewport.yToPrice(at.y);
	return point === null || price === null ? null : { ...point, price };
}
