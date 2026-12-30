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
	DrawingCrosshair,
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
	hitDrawingByFinger,
	movedDrawing,
	offsetCopy,
	placeOf,
	pointAt,
	withMovedPoint,
} from "@/features/candle-chart/drawings/viewport";

export interface DrawingEditorState {
	tool: ChartTool | null;
	selectedId: string | null;
	// A drawing is held by the mouse, and then dragged whole or by a point, or a
	// finger aims with the crosshair.
	grab: "held" | "drawing" | "point" | "aim" | null;
	// An undo takes back the placed points or the move of a point, not a saved
	// change.
	unfinished: boolean;
}

interface DrawingEditorInput {
	// Without drawings there is only the ruler.
	drawings?: ChartDrawings;
	editable: boolean;
	// The interval of the chart, null until it is drawn.
	interval: CandleInterval | null;
}

// What a finger does with the crosshair, which it moves from any place: it
// places the next point of the unfinished drawing, or moves a point of a saved
// one.
interface Aim {
	// Where the crosshair is.
	at: ChartDrawingPoint;
	// The point to move, null for an unfinished drawing.
	target: { drawing: ChartDrawing; index: number } | null;
}

interface PressBase {
	start: ScreenPoint;
	// The pointer went too far for a click.
	moved: boolean;
	hit: DrawingHit | null;
}
interface MousePress extends PressBase {
	by: "mouse";
	// Where a drawing that can be dragged is held.
	anchor: ChartDrawingPoint | null;
}
interface FingerPress extends PressBase {
	by: "finger";
	// The aim and the place of its crosshair when the finger came down.
	aim: Aim | null;
	crosshair: ScreenPoint | null;
}

export interface DrawingEditor {
	getState(): DrawingEditorState;
	// Reports every change of the state and of what is drawn.
	subscribe(listener: () => void): () => void;
	// The drawings to edit, set on every render.
	setInput(input: DrawingEditorInput): void;
	selectTool(tool: ChartTool | null): void;
	// Drops the tool, the unfinished drawing, the crosshair and the selection.
	reset(): void;
	// While the ruler measures, clicks belong to it.
	setMeasuring(measuring: boolean): void;
	change(settings: Partial<DrawingSettings>): void;
	remove(): void;
	// These return whether there was something to do.
	undo(): boolean;
	redo(): boolean;
	// Whether the last click was made with a drawing tool, or for a double
	// click, either of its clicks.
	tookClick(): boolean;
	tookDoubleClick(): boolean;
	scene(viewport: DrawingViewport): DrawingScene;
	// With Shift and no drawing tool, a press is for the ruler. Returns whether
	// the press is for the drawings.
	press(at: ScreenPoint, viewport: DrawingViewport, shiftKey: boolean): boolean;
	// The same for a finger, which aims with the crosshair instead of dragging.
	touch(at: ScreenPoint, viewport: DrawingViewport): boolean;
	move(at: ScreenPoint, viewport: DrawingViewport): void;
	release(at: ScreenPoint, viewport: DrawingViewport): void;
	cancelPress(): void;
	// Returns whether the command did something.
	run(command: DrawingCommand, viewport: DrawingViewport): boolean;
}

// The state of the drawing tools of one chart: idle, drawing point by point,
// holding a drawing, or aiming with the crosshair. It lives above the chart
// canvas, so it survives a change of the candle interval.
export function createDrawingEditor(): DrawingEditor {
	const listeners = new Set<() => void>();
	let state: DrawingEditorState = {
		grab: null,
		selectedId: null,
		tool: null,
		unfinished: false,
	};
	let input: DrawingEditorInput = { editable: false, interval: null };
	let measuring = false;
	// The placed points of the unfinished drawing and the one that follows the
	// pointer.
	let placed: ChartDrawingPoint[] = [];
	let cursor: ChartDrawingPoint | null = null;
	let press: MousePress | FingerPress | null = null;
	let aim: Aim | null = null;
	// The dragged drawing as it is now.
	let dragged: ChartDrawing | null = null;
	let copied: ChartDrawing | null = null;
	// Whether the last two presses were made with a drawing tool or an aim.
	let toolPresses = { last: false, previous: false };

	const grab = (): DrawingEditorState["grab"] => {
		if (aim !== null) return "aim";
		if (press?.by !== "mouse" || press.anchor === null) return null;
		if (dragged === null) return "held";
		return press.hit?.part.kind === "point" ? "point" : "drawing";
	};
	const update = (
		change: Partial<Pick<DrawingEditorState, "selectedId" | "tool">> = {},
	) => {
		const next = {
			...state,
			...change,
			grab: grab(),
			unfinished: placed.length > 0 || (aim !== null && aim.target !== null),
		};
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
	// The drawing whose point follows the crosshair, as it is now.
	const aimed = (viewport: DrawingViewport): ChartDrawing | null => {
		if (aim === null || aim.target === null) return null;
		const { drawing, index } = aim.target;
		return withMovedPoint(viewport, drawing, index, aim.at);
	};
	// The drawings visible on the interval of the chart. A moved one stays in
	// hand whatever happens to the saved one.
	const drawn = (viewport: DrawingViewport): DrawnDrawing[] => {
		const inHand = dragged ?? aimed(viewport);
		return (inHand === null ? items() : withDrawing(items(), inHand)).flatMap(
			(item) =>
				item.intervals.includes(viewport.interval)
					? (drawnDrawing(viewport, item) ?? [])
					: [],
		);
	};
	const crosshair = (viewport: DrawingViewport): DrawingCrosshair | null => {
		const place = aim && placeOf(viewport, aim.at);
		return aim && place && { place, point: aim.at };
	};
	const dropUnfinished = () => {
		placed = [];
		cursor = null;
	};
	const cancelPress = () => {
		if (press === null) return;
		if (press.by === "finger") aim = press.aim;
		press = null;
		dragged = null;
		update();
	};
	// The caller reports the change.
	const endAim = () => {
		if (aim === null) return;
		cancelPress();
		aim = null;
	};
	const commitMove = (drawing: ChartDrawing, after: ChartDrawing) => {
		if (equal(drawing, after)) return;
		// The saved drawing may have changed while it was in hand.
		const before = items().find(({ id }) => id === after.id) ?? null;
		input.drawings?.history.commit({ after, before });
	};
	const create = (drawing: ChartDrawing) => {
		dropUnfinished();
		endAim();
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
		endAim();
		input.drawings?.history.commit({ after: null, before: drawing });
		update({ selectedId: null });
		return true;
	};
	const undo = () => {
		if (!input.editable || press !== null) return false;
		if (state.unfinished) {
			if (placed.length > 0) placed = [];
			else endAim();
			update();
		} else {
			input.drawings?.history.undo();
		}
		return true;
	};
	const redo = () => {
		if (!input.editable || press !== null || state.unfinished) return false;
		input.drawings?.history.redo();
		return true;
	};
	const tap = (
		hit: DrawingHit | null,
		at: ScreenPoint,
		viewport: DrawingViewport,
	) => {
		const kind = drawingKind();
		if (aim === null) {
			if (kind === null) {
				aim = hit === null || locked() ? null : aimAtHit(viewport, hit);
				update({ selectedId: hit?.drawing.id ?? null });
				return;
			}
			const point = insidePane(at, viewport.pane)
				? pointAt(viewport, at)
				: null;
			aim = point && { at: point, target: null };
			update();
			return;
		}
		if (kind !== null) {
			// The crosshair stays on the placed point until it is moved.
			if (!equal(placed.at(-1), aim.at)) place(kind, aim.at);
			return;
		}
		const { target } = aim;
		const after = aimed(viewport);
		aim = null;
		if (target !== null && after !== null) commitMove(target.drawing, after);
		update();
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
			if (press?.by !== "finger" && drawingKind() !== null) {
				if (insidePane(at, viewport.pane)) cursor = pointAt(viewport, at);
				else if (placed.length === 0) cursor = null;
				update();
			}
			if (press === null) return;
			const { hit, start } = press;
			press.moved ||=
				Math.abs(at.x - start.x) + Math.abs(at.y - start.y) >=
				drawingDragDistance;
			if (!press.moved) return;
			if (press.by === "finger") {
				if (aim === null || press.crosshair === null) return;
				const { x, y } = press.crosshair;
				const place = { x: x + at.x - start.x, y: y + at.y - start.y };
				const point = pointAt(viewport, clampToPane(place, viewport.pane));
				if (point === null) return;
				aim = { ...aim, at: point };
				update();
				return;
			}
			const { anchor } = press;
			if (hit === null || anchor === null) return;
			const to = clampToPane(at, viewport.pane);
			if (hit.part.kind === "point") {
				const point = pointAt(viewport, to);
				dragged =
					point === null
						? hit.drawing
						: withMovedPoint(viewport, hit.drawing, hit.part.index, point);
			} else {
				dragged = movedDrawing(viewport, hit.drawing, anchor, to);
			}
			update({ selectedId: hit.drawing.id });
		},
		press(at, viewport, shiftKey) {
			const kind = drawingKind();
			toolPresses = { last: kind !== null, previous: toolPresses.last };
			cancelPress();
			if (aim !== null) {
				endAim();
				update();
			}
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
			press = { anchor: position, by: "mouse", hit, moved: false, start: at };
			if (position !== null) update();
			return kind !== null || hit !== null;
		},
		redo,
		release(at, viewport) {
			if (press === null) return;
			const { by, hit, moved } = press;
			const after = dragged;
			press = null;
			dragged = null;
			if (by === "finger") {
				if (!moved) tap(hit, at, viewport);
				return;
			}
			const kind = drawingKind();
			if (kind !== null) {
				const point =
					!moved && insidePane(at, viewport.pane)
						? pointAt(viewport, at)
						: null;
				if (point !== null) place(kind, point);
				return;
			}
			if (hit !== null && after !== null) commitMove(hit.drawing, after);
			update({
				selectedId: moved ? state.selectedId : (hit?.drawing.id ?? null),
			});
		},
		remove,
		reset() {
			dropUnfinished();
			cancelPress();
			endAim();
			update({ selectedId: null, tool: null });
		},
		run(command, viewport) {
			if (!input.editable || press !== null) return false;
			switch (command) {
				case "cancel": {
					endAim();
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
					if (copied === null || state.unfinished) return false;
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
				case "redo":
					return redo();
				case "remove":
					return remove();
				case "undo":
					return undo();
			}
		},
		scene(viewport) {
			const kind = drawingKind();
			const drawings = drawn(viewport);
			if (kind !== null) {
				const next = aim?.at ?? cursor;
				const points = next === null ? placed : [...placed, next];
				const unfinished = drawnDrawing(viewport, {
					...newDrawingSettings,
					id: "",
					kind,
					points,
				});
				return {
					crosshair: crosshair(viewport),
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
				crosshair: crosshair(viewport),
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
			endAim();
			update({ selectedId: tool === null ? state.selectedId : null, tool });
		},
		setInput(next) {
			const previous = input;
			const wasLocked = locked();
			input = next;
			if (previous.editable && !next.editable) {
				dropUnfinished();
				cancelPress();
				endAim();
				update();
			}
			const { interval } = next;
			// The lock may close in another tab while a drawing is in hand.
			if (!wasLocked && locked()) cancelPress();
			if (aim !== null) {
				const target = aim.target?.drawing.id;
				if (
					(!wasLocked && locked()) ||
					interval !== previous.interval ||
					(target !== undefined && !items().some(({ id }) => id === target))
				) {
					endAim();
					update();
				}
			}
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
		touch(at, viewport) {
			const kind = drawingKind();
			cancelPress();
			const aims = kind !== null || aim !== null;
			toolPresses = { last: aims, previous: toolPresses.last };
			const forRuler = measuring || state.tool === "measure";
			if (!input.editable || (!aims && forRuler)) return false;
			const hit =
				!aims && insidePane(at, viewport.pane)
					? hitDrawingByFinger(drawn(viewport), state.selectedId, at)
					: null;
			press = {
				aim,
				by: "finger",
				crosshair: aim && placeOf(viewport, aim.at),
				hit,
				moved: false,
				start: at,
			};
			return aims || hit !== null;
		},
		undo,
	};
}

// The crosshair on a point of a drawing, or null when a finger tapped another
// part of it.
function aimAtHit(
	viewport: DrawingViewport,
	{ drawing, part }: DrawingHit,
): Aim | null {
	if (part.kind !== "point") return null;
	const { index } = part;
	const point = drawing.points[index];
	const place = drawnDrawing(viewport, drawing)?.points[index];
	// A horizontal line is held in the middle of the pane, not at its time.
	const under = place && pointAt(viewport, place);
	return point && under
		? { at: { ...under, price: point.price }, target: { drawing, index } }
		: null;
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
