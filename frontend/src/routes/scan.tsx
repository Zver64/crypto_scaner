import { createFileRoute } from "@tanstack/react-router";

import { MarketScanScreen } from "@/features/market-scan/market-scan-screen";
import {
	parseMarketScanSearch,
	resultsTableSearchProps,
} from "@/routes/-market-scan-search";
import { useReplaceSearch } from "@/routes/-replace-search";
import {
	scanCriteriaFromSearch,
	scanCriteriaToSearch,
} from "@/routes/-scan-criteria-search";

export const Route = createFileRoute("/scan")({
	component: ScanPage,
	validateSearch: parseMarketScanSearch,
});

function ScanPage() {
	const search = Route.useSearch();
	const replaceSearch = useReplaceSearch();

	return (
		<MarketScanScreen
			initialCriteria={scanCriteriaFromSearch(search)}
			onCriteriaCommit={(criteria) => {
				replaceSearch(scanCriteriaToSearch(criteria));
			}}
			{...resultsTableSearchProps(search, replaceSearch)}
		/>
	);
}
