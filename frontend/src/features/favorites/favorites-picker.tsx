import { useState } from "react";

import type { VolatilitySettings } from "@/features/analysis/volatility-settings-form/types";
import { FavoritesTable } from "@/features/favorites/favorites-table";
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
		<FavoritesTable
			analysis={analysis}
			onRowClick={onSelect}
			onSortChange={setSort}
			onSymbolFilterChange={setSymbolFilter}
			sort={sort}
			symbolFilter={symbolFilter}
		/>
	);
}
