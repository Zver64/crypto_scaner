import { notifications } from "@mantine/notifications";
import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/api/fetch";
import { getListChartDrawingsQueryOptions } from "@/api/generated/api";
import type { ChartDrawing } from "@/api/generated/models";
import { createDrawingHistory } from "@/features/chart-drawings/drawing-history";
import { withPendingWrites } from "@/features/chart-drawings/drawing-queue";
import { chartDrawingsQueryOptions } from "@/features/chart-drawings/query-options";
import {
	closeSavedDrawingsQueues,
	savedDrawingsQueue,
} from "@/features/chart-drawings/saved-drawings";

vi.mock("@/api/fetch", () => ({ apiFetch: vi.fn<typeof apiFetch>() }));
vi.mock("@mantine/notifications", () => ({
	notifications: { show: vi.fn<typeof notifications.show>() },
}));

const symbol = "BTCUSDT";
const scope = "telegram-user:1";

function drawing(width: number): ChartDrawing {
	return {
		color: "blue",
		id: "a",
		extended: true,
		intervals: ["1d"],
		kind: "horizontal_line",
		points: [{ price: 1, time: "2026-03-10T00:00:00Z" }],
		width,
	};
}
const [first, second, third] = [drawing(1), drawing(2), drawing(3)];

// Requests wait for the test to answer them.
interface Request {
	method: string;
	width?: number;
	answer(data?: unknown): Promise<void>;
	fail(): Promise<void>;
}
let requests: Request[] = [];
const settled = () => new Promise<void>((resolve) => setTimeout(resolve, 5));

beforeEach(() => {
	requests = [];
	vi.mocked(apiFetch).mockImplementation(
		(_url, { body, method = "GET" }) =>
			new Promise((resolve, reject) => {
				requests.push({
					answer: (data) => {
						resolve({ data } as never);
						return settled();
					},
					fail: () => {
						reject(new Error("failed"));
						return settled();
					},
					method,
					width:
						typeof body === "string"
							? (JSON.parse(body) as ChartDrawing).width
							: undefined,
				});
			}),
	);
});
afterEach(() => vi.clearAllMocks());

const sent = () => requests.map(({ method, width }) => ({ method, width }));

// What an open coin page does with the drawings.
function openPage(queryClient: QueryClient) {
	const query = new QueryObserver(
		queryClient,
		getListChartDrawingsQueryOptions(symbol, {
			query: chartDrawingsQueryOptions(symbol, scope, true),
		}),
	);
	const close = query.subscribe(() => {});
	const queue = savedDrawingsQueue(queryClient, symbol, scope);
	return {
		close,
		history: createDrawingHistory(queue),
		items: () =>
			withPendingWrites(
				query.getCurrentResult().data ?? [],
				queue.getPending(),
			),
	};
}

describe("savedDrawingsQueue", () => {
	it("keeps the order of writes for a page opened again", async () => {
		const queryClient = new QueryClient();
		const page = openPage(queryClient);
		await requests[0]?.answer({ items: [first] });
		page.history.commit({ after: second, before: first });
		await settled();
		page.close();

		const reopened = openPage(queryClient);
		expect(reopened.items()).toEqual([second]);
		reopened.history.commit({ after: third, before: second });
		await settled();
		// The list requested by the reopened page is older than the writes.
		await requests[2]?.answer({ items: [first] });
		expect(reopened.items()).toEqual([third]);
		expect(sent()).toEqual([
			{ method: "GET", width: undefined },
			{ method: "PUT", width: 2 },
			{ method: "GET", width: undefined },
		]);
		await requests[1]?.answer(second);
		expect(sent()[3]).toEqual({ method: "PUT", width: 3 });
		await requests[3]?.answer(third);
		expect(reopened.items()).toEqual([third]);
		reopened.close();
	});

	it("loads the list again once after a failed write, when all are saved", async () => {
		const queryClient = new QueryClient();
		const page = openPage(queryClient);
		await requests[0]?.answer({ items: [first] });
		const other = { ...drawing(4), id: "b" };
		page.history.commit({ after: second, before: first });
		page.history.commit({ after: other, before: null });
		await settled();
		await requests[1]?.fail();
		expect(notifications.show).toHaveBeenCalledTimes(1);
		expect(page.items()).toEqual([first, other]);
		expect(sent().map(({ method }) => method)).toEqual(["GET", "PUT", "PUT"]);
		await requests[2]?.answer(other);
		expect(sent()[3]?.method).toBe("GET");
		// The write was saved, only its answer was lost.
		await requests[3]?.answer({ items: [second, other] });
		expect(page.items()).toEqual([second, other]);
		expect(requests).toHaveLength(4);
		page.close();
	});

	it("repeats a load that a write cancelled", async () => {
		const queryClient = new QueryClient();
		const page = openPage(queryClient);
		await requests[0]?.answer({ items: [first] });
		page.close();
		const reopened = openPage(queryClient);
		reopened.history.commit({ after: second, before: first });
		await settled();
		expect(sent().map(({ method }) => method)).toEqual(["GET", "GET", "PUT"]);
		await requests[2]?.answer(second);
		expect(sent()[3]?.method).toBe("GET");
		await requests[1]?.answer({ items: [first] });
		expect(reopened.items()).toEqual([second]);
		await requests[3]?.answer({ items: [second] });
		expect(reopened.items()).toEqual([second]);
		expect(requests).toHaveLength(4);
		reopened.close();
	});

	it.each(["answer", "fail"] as const)(
		"leaves nothing to the next user after a sign-out (late %s)",
		async (result) => {
			const queryClient = new QueryClient();
			const page = openPage(queryClient);
			await requests[0]?.answer({ items: [first] });
			page.history.commit({ after: second, before: first });
			page.history.commit({ after: third, before: second });
			await settled();
			closeSavedDrawingsQueues(queryClient);
			page.history.undo();
			page.close();
			queryClient.removeQueries();

			// The same query key: a browser does not know who has signed in.
			const next = openPage(queryClient);
			expect(next.items()).toEqual([]);
			const other = { ...drawing(4), id: "b" };
			await requests[2]?.answer({ items: [other] });
			await requests[1]?.[result](second);
			expect(next.items()).toEqual([other]);
			expect(notifications.show).not.toHaveBeenCalled();
			expect(sent().map(({ method }) => method)).toEqual(["GET", "PUT", "GET"]);
			next.close();
		},
	);
});
