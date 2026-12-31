import {
	type listScannerIndicatorsResponseSuccess,
	useListScannerIndicators,
} from "@/api/generated/api";

const selectIndicators = (response: listScannerIndicatorsResponseSuccess) =>
	response.data.items;

// The configured indicators in display order.
export function useScannerIndicators() {
	return useListScannerIndicators({
		query: { retry: false, select: selectIndicators },
	});
}
