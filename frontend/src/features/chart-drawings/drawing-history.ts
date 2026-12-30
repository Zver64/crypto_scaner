import type {
	DrawingChange,
	DrawingHistory,
} from "@/features/candle-chart/drawings/types";
import type { DrawingQueue } from "@/features/chart-drawings/drawing-queue";

interface DrawingHistoryState {
	canRedo: boolean;
	canUndo: boolean;
}

// A history that reports what it can take back.
export interface ObservableDrawingHistory extends DrawingHistory {
	getState(): DrawingHistoryState;
	subscribe(listener: () => void): () => void;
}

// The undo history of the drawings of one open coin page, which saves every
// change through the queue. A change that could not be saved is forgotten, a
// failed undo can be undone again, and a failed redo made again.
export function createDrawingHistory(
	queue: Pick<DrawingQueue, "add">,
): ObservableDrawingHistory {
	let undoable: DrawingChange[] = [];
	let redoable: DrawingChange[] = [];
	let state: DrawingHistoryState = { canRedo: false, canUndo: false };
	const listeners = new Set<() => void>();

	const set = (
		nextUndoable: DrawingChange[],
		nextRedoable: DrawingChange[],
	) => {
		undoable = nextUndoable;
		redoable = nextRedoable;
		const canRedo = redoable.length > 0;
		const canUndo = undoable.length > 0;
		if (state.canRedo === canRedo && state.canUndo === canUndo) return;
		state = { canRedo, canUndo };
		for (const listener of listeners) listener();
	};
	const without = (changes: DrawingChange[], change: DrawingChange) =>
		changes.filter((item) => item !== change);

	return {
		commit(change) {
			set([...undoable, change], []);
			queue.add({
				drawing: change.after,
				id: changedId(change),
				onFailed: () =>
					set(without(undoable, change), without(redoable, change)),
			});
		},
		getState: () => state,
		redo() {
			const change = redoable.at(-1);
			if (change === undefined) return;
			set([...undoable, change], redoable.slice(0, -1));
			queue.add({
				drawing: change.after,
				id: changedId(change),
				onFailed() {
					if (!undoable.includes(change)) return;
					set(without(undoable, change), [...redoable, change]);
				},
			});
		},
		subscribe(listener) {
			listeners.add(listener);
			return () => {
				listeners.delete(listener);
			};
		},
		undo() {
			const change = undoable.at(-1);
			if (change === undefined) return;
			set(undoable.slice(0, -1), [...redoable, change]);
			queue.add({
				drawing: change.before,
				id: changedId(change),
				onFailed() {
					// A new change has already dropped the undone ones.
					if (!redoable.includes(change)) return;
					set([...undoable, change], without(redoable, change));
				},
			});
		},
	};
}

function changedId({ after, before }: DrawingChange): string {
	return (before ?? after).id;
}
