import { UnstyledButton } from "@mantine/core";
import { useNavigate } from "@tanstack/react-router";

import type { MarketTable, TableRow } from "@/api/generated/models";
import { DataTable, type DataTableColumn } from "@/components/data-table";
import type { VolatilitySettings } from "@/features/analysis/volatility-settings-form/types";
import {
	type CellRenderer,
	cellRenderers,
} from "@/features/market-scan/results-table/cells";
import {
	type MarketScanSort,
	nextMarketScanSort,
	resolveTableSort,
	sortTableRows,
} from "@/features/market-scan/sort";
import { volatilitySettingsToSearch } from "@/routes/-volatility-settings-search";

interface MarketScanResultsTableProps {
	// Passed on to the coin page.
	settings: VolatilitySettings;
	table: MarketTable;
	rows: readonly TableRow[];
	sort: MarketScanSort | undefined;
	// Colors the symbols of coins with a COIN-M perpetual contract.
	highlightCoinM?: boolean;
	onSortChange(sort: MarketScanSort): void;
	// Opens a row; the coin page by default.
	onRowClick?(symbol: string): void;
}

// Columns, their order, rendering kinds, and sortability come from the backend
// table. Only the first column's position is fixed here: DataTable keeps it
// sticky.
export function MarketScanResultsTable({
	settings,
	table,
	rows,
	sort: requestedSort,
	highlightCoinM = true,
	onSortChange,
	onRowClick,
}: MarketScanResultsTableProps) {
	const navigate = useNavigate();
	const sort = resolveTableSort(table, requestedSort);
	const direction = sort.direction === "desc" ? "descending" : "ascending";
	const columns: DataTableColumn<TableRow>[] = table.columns.map(
		(column, index) => {
			const active = column.sortable && column.id === sort.column;
			// A kind newer than this bundle renders as unavailable.
			const render: CellRenderer | undefined = cellRenderers[column.kind];
			return {
				key: column.id,
				textAlign: index === 0 ? "left" : "center",
				cell: (row) =>
					render
						? render({
								cell: row.cells[column.id],
								column,
								highlightCoinM,
								row,
							})
						: "—",
				ariaSort: column.sortable ? (active ? direction : "none") : undefined,
				header: column.sortable ? (
					<UnstyledButton
						aria-label={`Sort by ${column.title}${active ? `, currently ${direction}` : ""}`}
						style={{ font: "inherit" }}
						onClick={() => onSortChange(nextMarketScanSort(sort, column.id))}
					>
						{column.title}
						{active ? (sort.direction === "desc" ? " ↓" : " ↑") : null}
					</UnstyledButton>
				) : (
					column.title
				),
			};
		},
	);

	return (
		<DataTable
			columns={columns}
			rowNumbers
			rows={sortTableRows(rows, sort)}
			getRowKey={(row) => row.symbol}
			onRowClick={(row) => {
				if (onRowClick) {
					onRowClick(row.symbol);
					return;
				}
				void navigate({
					params: { symbol: row.symbol },
					search: volatilitySettingsToSearch(settings),
					to: "/instruments/$symbol",
				});
			}}
		/>
	);
}
