import type {
	DrawingChange,
	DrawingHistory,
} from "@/features/candle-chart/drawings/types";
import type { DrawingQueue } from "@/features/chart-drawings/drawing-queue";

// The undo history of the drawings of one open coin page, which saves every
// change through the queue. A change that could not be saved is forgotten, a
// failed undo can be undone again, and a failed redo made again.
export function createDrawingHistory(
	queue: Pick<DrawingQueue, "add">,
): DrawingHistory {
	let undoable: DrawingChange[] = [];
	let redoable: DrawingChange[] = [];

	const forget = (change: DrawingChange) => {
		undoable = undoable.filter((item) => item !== change);
		redoable = redoable.filter((item) => item !== change);
	};

	return {
		commit(change) {
			undoable = [...undoable, change];
			redoable = [];
			queue.add({
				drawing: change.after,
				id: changedId(change),
				onFailed: () => forget(change),
			});
		},
		redo() {
			const change = redoable.at(-1);
			if (change === undefined) return;
			redoable = redoable.slice(0, -1);
			undoable = [...undoable, change];
			queue.add({
				drawing: change.after,
				id: changedId(change),
				onFailed() {
					if (!undoable.includes(change)) return;
					forget(change);
					redoable = [...redoable, change];
				},
			});
		},
		undo() {
			const change = undoable.at(-1);
			if (change === undefined) return;
			undoable = undoable.slice(0, -1);
			redoable = [...redoable, change];
			queue.add({
				drawing: change.before,
				id: changedId(change),
				onFailed() {
					// A new change has already dropped the undone ones.
					if (!redoable.includes(change)) return;
					forget(change);
					undoable = [...undoable, change];
				},
			});
		},
	};
}

function changedId({ after, before }: DrawingChange): string {
	return (before ?? after).id;
}
