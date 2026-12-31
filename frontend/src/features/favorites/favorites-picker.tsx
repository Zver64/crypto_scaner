import { useState } from "react";

import type { VolatilitySettings } from "@/features/analysis/volatility-settings-form/types";
import { CoinList } from "@/features/coin-list/coin-list";
import { FavoritesNotice } from "@/features/favorites/favorites-notice";
import { useFavoritesAnalysis } from "@/features/favorites/use-favorites-analysis";
import type { MarketScanSort } from "@/features/market-scan/sort";

interface FavoritesPickerProps {
	onSelect(symbol: string): void;
	settings: VolatilitySettings;
}

// The favorites table to choose a coin from.
export function FavoritesPicker({ onSelect, settings }: FavoritesPickerProps) {
	const analysis = useFavoritesAnalysis(settings);
	const [sort, setSort] = useState<MarketScanSort>();
	const [symbolFilter, setSymbolFilter] = useState("");
	return (
		<CoinList
			loading={analysis.pending}
			notice={<FavoritesNotice analysis={analysis} />}
			onRowClick={onSelect}
			onSortChange={setSort}
			onSymbolFilterChange={setSymbolFilter}
			settings={settings}
			sort={sort}
			symbolFilter={symbolFilter}
			table={analysis.table}
			title="Favorites"
		/>
	);
}
