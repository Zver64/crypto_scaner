import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";
import type { VolatilitySettingsStateProps } from "@/features/analysis/volatility-settings-form/types";
import { CoinListPage } from "@/features/coin-list/coin-list-page";
import { FavoritesNotice } from "@/features/favorites/favorites-notice";
import { useFavoritesAnalysis } from "@/features/favorites/use-favorites-analysis";
import type { ResultsTableStateProps } from "@/features/market-scan/results-table/types";

export function FavoritesScreen(
	props: VolatilitySettingsStateProps & ResultsTableStateProps,
) {
	const wide = useWideLayout();
	const analysis = useFavoritesAnalysis(props.settings);
	return (
		<CoinListPage
			{...props}
			// The previous table stays visible while new settings are analyzed.
			applying={analysis.query.isPlaceholderData}
			loading={analysis.pending}
			notice={<FavoritesNotice analysis={analysis} fillHeight={wide} />}
			page="/favorites"
			table={analysis.table}
			title="Favorites"
		/>
	);
}
