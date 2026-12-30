import type { ChartDrawing } from "@/api/generated/models";
import {
	withDrawing,
	withoutDrawing,
} from "@/features/candle-chart/drawings/utils";

export interface DrawingWrite {
	id: string;
	// The drawing to save, or null to delete it.
	drawing: ChartDrawing | null;
	// Called when the write failed or was dropped with a failed one.
	onFailed(): void;
}

interface DrawingQueueOptions {
	save(drawing: ChartDrawing): Promise<unknown>;
	remove(id: string): Promise<unknown>;
	// Called when no writes are left, unless the queue is closed.
	onEmpty(): void;
}

export interface DrawingQueue {
	// A closed queue takes no writes.
	add(write: DrawingWrite): void;
	// Drops the waiting writes for good. A write in flight still finishes.
	close(): void;
	isClosed(): boolean;
	// The writes the server has not confirmed yet, in order. They keep their
	// reference until they change.
	getPending(): readonly DrawingWrite[];
	subscribe(listener: () => void): () => void;
}

// Saves changes one after another, so an older write never replaces a newer
// one.
export function createDrawingQueue({
	onEmpty,
	remove,
	save,
}: DrawingQueueOptions): DrawingQueue {
	const listeners = new Set<() => void>();
	let pending: readonly DrawingWrite[] = [];
	let saving = false;
	let closed = false;

	const setPending = (next: readonly DrawingWrite[]) => {
		pending = next;
		for (const listener of listeners) listener();
	};
	const run = async () => {
		if (saving) return;
		saving = true;
		for (let write = pending[0]; write !== undefined; write = pending[0]) {
			const { drawing, id } = write;
			try {
				await (drawing === null ? remove(id) : save(drawing));
				setPending(pending.slice(1));
			} catch {
				// The waiting writes of the same drawing build on the failed one.
				const failed = pending.filter((item) => item.id === id);
				for (const item of [...failed].reverse()) item.onFailed();
				setPending(pending.filter((item) => item.id !== id));
			}
		}
		saving = false;
		if (!closed) onEmpty();
	};

	return {
		add(write) {
			if (closed) return;
			setPending([...pending, write]);
			void run();
		},
		close() {
			closed = true;
			setPending([]);
		},
		getPending: () => pending,
		isClosed: () => closed,
		subscribe(listener) {
			listeners.add(listener);
			return () => {
				listeners.delete(listener);
			};
		},
	};
}

// The drawings with the writes on top of what the server has. A drawing that
// is not there goes last, as on the server.
export function withPendingWrites(
	drawings: readonly ChartDrawing[],
	pending: readonly DrawingWrite[],
): readonly ChartDrawing[] {
	return pending.reduce(
		(items, { drawing, id }) =>
			drawing === null
				? withoutDrawing(items, id)
				: withDrawing(items, drawing),
		drawings,
	);
}
