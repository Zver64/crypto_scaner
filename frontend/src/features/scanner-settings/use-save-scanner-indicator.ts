import { notifications } from "@mantine/notifications";
import { useQueryClient } from "@tanstack/react-query";

import {
	getAnalyzeMarketQueryKey,
	getListChartIndicatorsQueryKey,
	getListScannerIndicatorsQueryKey,
	type listScannerIndicatorsResponseSuccess,
	useUpdateScannerIndicator,
} from "@/api/generated/api";
import type { ScannerIndicator } from "@/api/generated/models";
import {
	mutationErrorMessage,
	shownIntervals,
} from "@/features/scanner-settings/utils";

export function useSaveScannerIndicator(indicator: ScannerIndicator) {
	const queryClient = useQueryClient();
	return useUpdateScannerIndicator({
		mutation: {
			onError: (error) => {
				notifications.show({
					color: "red",
					message: mutationErrorMessage(error),
					title: "Indicator change failed",
				});
			},
			onSuccess: async (response) => {
				// A list request started before this save must not overwrite it.
				await queryClient.cancelQueries({
					queryKey: getListScannerIndicatorsQueryKey(),
				});
				queryClient.setQueryData<listScannerIndicatorsResponseSuccess>(
					getListScannerIndicatorsQueryKey(),
					(current) =>
						current && {
							...current,
							data: {
								...current.data,
								items: current.data.items.map((indicator) =>
									indicator.id === response.data.id ? response.data : indicator,
								),
							},
						},
				);
				// Periods and scale do not change other indicators or strategy
				// variables. The analyses only become stale; the chart catalogs of an
				// open coin page are refetched, so its chart redraws.
				const charts = new Set([
					...shownIntervals(indicator.periods, "show_in_chart"),
					...shownIntervals(response.data.periods, "show_in_chart"),
				]);
				for (const interval of charts) {
					void queryClient.invalidateQueries({
						queryKey: getListChartIndicatorsQueryKey({ interval }),
					});
				}
				if (
					shownIntervals(indicator.periods, "show_in_table").join() !==
					shownIntervals(response.data.periods, "show_in_table").join()
				) {
					// Favorites analyses are market analyses of their universe.
					void queryClient.invalidateQueries({
						queryKey: getAnalyzeMarketQueryKey().slice(0, 2),
						refetchType: "none",
					});
				}
			},
		},
	});
}
