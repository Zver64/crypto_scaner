import { Center, Loader } from "@mantine/core";
import type { ReactNode } from "react";

import type { MarketTable } from "@/api/generated/models";
import { EmptyState } from "@/components/empty-state";
import type { VolatilitySettings } from "@/features/analysis/volatility-settings-form/types";
import { MarketScanResultsTable } from "@/features/market-scan/results-table";
import { SymbolFilter } from "@/features/market-scan/results-table/symbol-filter";
import type { ResultsTableStateProps } from "@/features/market-scan/results-table/types";
import { filterMarketScanRows } from "@/features/market-scan/results-table/utils";

export interface CoinListProps extends ResultsTableStateProps {
	highlightCoinM?: boolean;
	loading: boolean;
	// Explains why there are no coins: an error or an empty list.
	notice: ReactNode;
	// Opens a coin; its page by default.
	onRowClick?(symbol: string): void;
	settings: VolatilitySettings;
	table: MarketTable | undefined;
	title: string;
}

// The table of coins with its symbol filter, or what stands in for it. Its
// blocks belong in a flex column, which sets the gap between them.
export function CoinList({
	highlightCoinM,
	loading,
	notice,
	onRowClick,
	onSortChange,
	onSymbolFilterChange,
	settings,
	sort,
	symbolFilter,
	table,
	title,
}: CoinListProps) {
	const rows = filterMarketScanRows(table?.rows ?? [], symbolFilter);
	return (
		<>
			{loading ? (
				<Center mih={180}>
					<Loader aria-label={`Loading ${title}`} />
				</Center>
			) : null}
			{notice}
			{table && table.rows.length > 0 ? (
				<>
					<SymbolFilter
						label={`Filter ${title} by symbol`}
						onChange={onSymbolFilterChange}
						value={symbolFilter}
					/>
					{rows.length > 0 ? (
						<MarketScanResultsTable
							highlightCoinM={highlightCoinM}
							onRowClick={onRowClick}
							onSortChange={onSortChange}
							rows={rows}
							settings={settings}
							sort={sort}
							table={table}
						/>
					) : (
						<EmptyState
							description="Clear or change the filter to see all instruments."
							fillHeight
							title="No instruments match this symbol filter."
						/>
					)}
				</>
			) : null}
		</>
	);
}
