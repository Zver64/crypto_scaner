import { describe, expect, it } from "vitest";

import type { ChartDrawing } from "@/api/generated/models";
import {
	withDrawing,
	withoutDrawing,
} from "@/features/candle-chart/drawings/utils";
import { createDrawingHistory } from "@/features/chart-drawings/drawing-history";
import {
	createDrawingQueue,
	withPendingWrites,
} from "@/features/chart-drawings/drawing-queue";

function drawing(id: string, width = 2): ChartDrawing {
	return {
		color: "blue",
		id,
		extended: true,
		intervals: ["1d"],
		kind: "horizontal_line",
		points: [{ price: 1, time: "2026-03-10T00:00:00Z" }],
		width,
	};
}

// A server that answers the oldest request when told to.
function setUp(saved: ChartDrawing[] = []) {
	let server: readonly ChartDrawing[] = saved;
	const requests: { apply(): void; fail(): void }[] = [];
	const request = (change: () => void) =>
		new Promise<void>((resolve, reject) => {
			requests.push({
				apply: () => {
					change();
					resolve();
				},
				fail: () => reject(new Error("failed")),
			});
		});
	const queue = createDrawingQueue({
		onEmpty() {},
		remove: (id) =>
			request(() => {
				server = withoutDrawing(server, id);
			}),
		save: (item) =>
			request(() => {
				server = withDrawing(server, item);
			}),
	});
	const answer = async (result: "apply" | "fail") => {
		requests.shift()?.[result]();
		await new Promise((resolve) => setTimeout(resolve));
	};
	return {
		answer,
		history: createDrawingHistory(queue),
		pending: queue.getPending,
		requests,
		server: () => server,
		shown: () => withPendingWrites(server, queue.getPending()),
	};
}

const original = drawing("a");
const wide = drawing("a", 3);
const wider = drawing("a", 4);

describe("createDrawingHistory", () => {
	it("shows changes at once and saves them one after another", async () => {
		const { answer, history, pending, requests, server, shown } = setUp([
			original,
		]);
		history.commit({ after: wide, before: original });
		history.commit({ after: wider, before: wide });
		expect(shown()).toEqual([wider]);
		expect(requests).toHaveLength(1);
		await answer("apply");
		expect(server()).toEqual([wide]);
		expect(shown()).toEqual([wider]);
		await answer("apply");
		expect(server()).toEqual([wider]);
		expect(pending()).toEqual([]);
	});

	it("takes back a failed change with the ones made on top of it", async () => {
		const { answer, history, requests, shown } = setUp([original]);
		const other = drawing("b");
		history.commit({ after: wide, before: original });
		history.commit({ after: other, before: null });
		history.commit({ after: wider, before: wide });
		await answer("fail");
		expect(shown()).toEqual([original, other]);
		await answer("apply");
		expect(requests).toEqual([]);
		// Only the step of the other drawing is left.
		history.undo();
		history.undo();
		expect(shown()).toEqual([original]);
	});

	it("can undo again after a failed undo, and redo after a failed redo", async () => {
		const { answer, history, shown } = setUp([original]);
		history.commit({ after: null, before: original });
		await answer("apply");
		history.undo();
		expect(shown()).toEqual([original]);
		await answer("fail");
		expect(shown()).toEqual([]);
		history.undo();
		await answer("apply");
		history.redo();
		await answer("fail");
		expect(shown()).toEqual([original]);
		history.redo();
		expect(shown()).toEqual([]);
	});

	it("forgets a change that failed after it was undone", async () => {
		const { answer, history, pending, shown } = setUp([original]);
		history.commit({ after: wide, before: original });
		history.undo();
		await answer("fail");
		history.redo();
		history.undo();
		expect(pending()).toEqual([]);
		expect(shown()).toEqual([original]);
	});

	it("reports what can be undone and redone, also after a failure", async () => {
		const { answer, history } = setUp([original]);
		let shown = history.getState();
		history.subscribe(() => {
			shown = history.getState();
		});
		history.commit({ after: wide, before: original });
		expect(shown).toEqual({ canRedo: false, canUndo: true });
		history.undo();
		expect(shown).toEqual({ canRedo: true, canUndo: false });
		await answer("fail");
		expect(shown).toEqual({ canRedo: false, canUndo: false });
	});

	it("drops the undone changes after a new one", () => {
		const { history, shown } = setUp([original]);
		history.commit({ after: wide, before: original });
		history.undo();
		history.commit({ after: wider, before: original });
		history.redo();
		expect(shown()).toEqual([wider]);
	});
});
