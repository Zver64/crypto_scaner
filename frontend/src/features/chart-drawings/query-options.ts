import {
	getListChartDrawingsQueryKey,
	type listChartDrawingsResponseSuccess,
} from "@/api/generated/api";
import { scopedUserQueryKey } from "@/features/favorites/user-query-scope";

const selectDrawings = (response: listChartDrawingsResponseSuccess) =>
	response.data.items;

export function chartDrawingsQueryKey(symbol: string, scope: string) {
	return scopedUserQueryKey(getListChartDrawingsQueryKey(symbol), scope);
}

export function chartDrawingsQueryOptions(
	symbol: string,
	scope: string,
	enabled: boolean,
) {
	return {
		enabled,
		meta: {
			errorNotification: {
				id: `chart-drawings-${symbol}-error`,
				initialLoadOnly: true,
				title: "Drawings failed",
			},
			userScoped: true,
		},
		queryKey: chartDrawingsQueryKey(symbol, scope),
		retry: false,
		select: selectDrawings,
	} as const;
}
