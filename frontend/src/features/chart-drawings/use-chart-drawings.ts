import { useLocalStorage } from "@mantine/hooks";
import { useQueryClient } from "@tanstack/react-query";
import { useState, useSyncExternalStore } from "react";

import { useListChartDrawings } from "@/api/generated/api";
import type { ChartDrawing } from "@/api/generated/models";
import type { ChartDrawings } from "@/features/candle-chart/drawings/types";
import { createDrawingHistory } from "@/features/chart-drawings/drawing-history";
import { withPendingWrites } from "@/features/chart-drawings/drawing-queue";
import { chartDrawingsQueryOptions } from "@/features/chart-drawings/query-options";
import { savedDrawingsQueue } from "@/features/chart-drawings/saved-drawings";
import { useUserAccessBlocked } from "@/features/favorites/access-block";
import { telegramUserScope } from "@/features/favorites/user-query-scope";

const noDrawings: readonly ChartDrawing[] = [];

// The user's drawings on a coin. The query cache holds what the server has,
// and the changes on their way to it are shown on top.
export function useChartDrawings(
	symbol: string,
	enabled: boolean,
): ChartDrawings {
	const queryClient = useQueryClient();
	const scope = telegramUserScope();
	const accessBlocked = useUserAccessBlocked(scope);
	const query = useListChartDrawings(symbol, {
		query: chartDrawingsQueryOptions(symbol, scope, enabled && !accessBlocked),
	});
	const [{ history, queue }] = useState(() => {
		const queue = savedDrawingsQueue(queryClient, symbol, scope);
		return { history: createDrawingHistory(queue), queue };
	});
	const pending = useSyncExternalStore(
		queue.subscribe,
		queue.getPending,
		queue.getPending,
	);
	const { canRedo, canUndo } = useSyncExternalStore(
		history.subscribe,
		history.getState,
		history.getState,
	);
	// One lock for the drawings of every coin, kept in this browser.
	const [locked, setLocked] = useLocalStorage({
		defaultValue: false,
		getInitialValueInEffect: false,
		key: "chart-drawings-locked",
	});
	return {
		canRedo,
		canUndo,
		history,
		items: withPendingWrites(query.data ?? noDrawings, pending),
		loaded: query.data !== undefined,
		locked,
		setLocked,
	};
}
