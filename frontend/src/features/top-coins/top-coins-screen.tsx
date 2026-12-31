import {
	analyzeMarket,
	type analyzeMarketResponseSuccess,
	useAnalyzeMarket,
} from "@/api/generated/api";
import { EmptyState } from "@/components/empty-state";
import { hasExpectedMarketScanResult } from "@/features/analysis/semantics";
import type { VolatilitySettingsStateProps } from "@/features/analysis/volatility-settings-form/types";
import { CoinListPage } from "@/features/coin-list/coin-list-page";
import type { ResultsTableStateProps } from "@/features/market-scan/results-table/types";
import {
	buildTopCoinsCriteria,
	topCoinsPages,
} from "@/features/top-coins/top-coins";
import { unexpectedApiError } from "@/utils/api-error";
import { useBusinessRequestPermission } from "@/utils/business-request-context";

const selectAnalysis = (response: analyzeMarketResponseSuccess) =>
	response.data;

interface TopCoinsScreenProps
	extends VolatilitySettingsStateProps, ResultsTableStateProps {
	page: keyof typeof topCoinsPages;
}

export function TopCoinsScreen({ page, ...state }: TopCoinsScreenProps) {
	const {
		highlightCoinM,
		request: requestOptions,
		title,
	} = topCoinsPages[page];
	const permission = useBusinessRequestPermission();
	const criteria = buildTopCoinsCriteria(state.settings);
	const request = { criteria, ...requestOptions };
	const query = useAnalyzeMarket(request, {
		query: {
			enabled: permission.allowed,
			// Keeps the previous table visible until the new one arrives.
			gcTime: Number.POSITIVE_INFINITY,
			meta: {
				errorNotification: {
					id: `${page}-error`,
					title: `${title} failed`,
				},
			},
			// Validated when fetched, so an unexpected response fails the query
			// and reaches the query cache error handler.
			queryFn: async ({ signal }) => {
				const response = await analyzeMarket(request, { signal });
				if (!hasExpectedMarketScanResult(response.data, criteria)) {
					throw unexpectedApiError();
				}
				return response;
			},
			refetchOnMount: "always",
			retry: false,
			select: selectAnalysis,
		},
	});
	const table = query.data?.table;
	return (
		<CoinListPage
			{...state}
			applying={query.isLoading}
			highlightCoinM={highlightCoinM}
			loading={query.isFetching && !table}
			notice={
				table?.rows.length === 0 ? (
					<EmptyState fillHeight title="No market cap data is available." />
				) : query.error && !table ? (
					<EmptyState
						description="Try again when market data is available."
						fillHeight
						title="Unable to load the top coins."
					/>
				) : null
			}
			page={`/${page}`}
			table={table}
			title={title}
		/>
	);
}
