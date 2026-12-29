import {
	getListPriceAlertsQueryKey,
	type listPriceAlertsResponseSuccess,
} from "@/api/generated/api";
import { scopedUserQueryKey } from "@/features/favorites/user-query-scope";

const selectAlerts = (response: listPriceAlertsResponseSuccess) =>
	response.data;

// The query options of the alerts panel. An access error drops the failed
// query while the panel is on screen, which would request it again at once, so
// the panel waits until the block of the user's access ends.
export function priceAlertsQueryOptions(
	symbol: string,
	scope: string,
	accessBlocked: boolean,
) {
	return {
		enabled: !accessBlocked,
		meta: { userScoped: true },
		queryKey: scopedUserQueryKey(getListPriceAlertsQueryKey(symbol), scope),
		refetchInterval: 15_000,
		refetchOnMount: "always",
		retry: false,
		select: selectAlerts,
	} as const;
}
