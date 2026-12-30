import { notifications } from "@mantine/notifications";
import { MutationObserver, type QueryClient } from "@tanstack/react-query";

import {
	getDeleteChartDrawingMutationOptions,
	getSaveChartDrawingMutationOptions,
	type listChartDrawingsResponseSuccess,
} from "@/api/generated/api";
import type { ChartDrawing } from "@/api/generated/models";
import {
	withDrawing,
	withoutDrawing,
} from "@/features/candle-chart/drawings/utils";
import {
	createDrawingQueue,
	type DrawingQueue,
} from "@/features/chart-drawings/drawing-queue";
import { chartDrawingsQueryKey } from "@/features/chart-drawings/query-options";
import { type ApiError, describeApiError } from "@/utils/api-error";

// A coin page opened again finds the writes of the previous one here: it shows
// them and saves its own after them.
const queues = new WeakMap<QueryClient, Map<string, DrawingQueue>>();

// The only queue that saves the drawings of a user on a coin.
export function savedDrawingsQueue(
	queryClient: QueryClient,
	symbol: string,
	scope: string,
): DrawingQueue {
	const clientQueues = queues.get(queryClient) ?? new Map();
	queues.set(queryClient, clientQueues);
	const key = JSON.stringify([scope, symbol]);
	const queue =
		clientQueues.get(key) ?? createSavedQueue(queryClient, symbol, scope);
	clientQueues.set(key, queue);
	return queue;
}

// Drops the unsaved drawings of a user who signed out, so that they are not
// saved for or shown to the next one.
export function closeSavedDrawingsQueues(queryClient: QueryClient) {
	for (const queue of queues.get(queryClient)?.values() ?? []) queue.close();
	queues.delete(queryClient);
}

function createSavedQueue(
	queryClient: QueryClient,
	symbol: string,
	scope: string,
): DrawingQueue {
	const queryKey = chartDrawingsQueryKey(symbol, scope);
	// The cached list may miss something: a failed write whose answer was lost
	// may have been saved, and a cancelled request brought nothing.
	let outdated = false;
	const mutation = {
		meta: { userScoped: true },
		onError(error: ApiError) {
			if (queue.isClosed()) return;
			outdated = true;
			notifications.show({
				color: "red",
				message: mutationErrorMessage(error),
				title: "Drawing failed",
			});
		},
	};
	// Observers outside React, since the writes outlive the page.
	const saving = new MutationObserver(
		queryClient,
		getSaveChartDrawingMutationOptions({ mutation }),
	);
	const removing = new MutationObserver(
		queryClient,
		getDeleteChartDrawingMutationOptions({ mutation }),
	);
	const updateList = async (
		update: (items: readonly ChartDrawing[]) => ChartDrawing[],
	) => {
		if (queue.isClosed()) return;
		// A list requested before the write would bring the old drawing back.
		if (queryClient.isFetching({ queryKey }) > 0) {
			outdated = true;
			await queryClient.cancelQueries({ queryKey });
		}
		queryClient.setQueryData<listChartDrawingsResponseSuccess>(
			queryKey,
			(response) =>
				response && {
					...response,
					data: { items: update(response.data.items) },
				},
		);
	};
	const queue = createDrawingQueue({
		onEmpty() {
			if (!outdated) return;
			outdated = false;
			void queryClient.invalidateQueries({ queryKey });
		},
		async remove(id) {
			await removing.mutate({ drawingId: id, symbol });
			await updateList((items) => withoutDrawing(items, id));
		},
		async save({ id, ...data }) {
			const { data: saved } = await saving.mutate({
				data,
				drawingId: id,
				symbol,
			});
			await updateList((items) => withDrawing(items, saved));
		},
	});
	return queue;
}

function mutationErrorMessage(error: ApiError): string {
	return describeApiError(error, {
		fallback: "The drawing could not be saved.",
		messages: {
			access_denied: "Your Telegram account no longer has access.",
			drawing_limit:
				"The maximum number of drawings for this instrument has been reached.",
			symbol_not_found: "This instrument is no longer active.",
		},
	});
}
