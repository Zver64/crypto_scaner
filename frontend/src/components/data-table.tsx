import {
	type ScrollAreaProps,
	Table,
	useMantineTheme,
	useMatches,
} from "@mantine/core";
import { themeToVars } from "@mantine/vanilla-extract";
import type { ReactNode } from "react";

import { PageBlock } from "@/components/page-block";
import { formatNumber } from "@/utils/number-format";

export interface DataTableColumn<Row> {
	ariaSort?: "ascending" | "descending" | "none";
	cell(row: Row): ReactNode;
	header: ReactNode;
	key: string;
	textAlign?: "center" | "left" | "right";
}

interface DataTableProps<Row> {
	columns: readonly DataTableColumn<Row>[];
	getRowKey(row: Row): string;
	onRowClick?(row: Row): void;
	// Numbers the rows in their displayed order, in a column before the others.
	rowNumbers?: boolean;
	rows: readonly Row[];
}

// Keeps the sticky cells under the scrollbars.
const scrollAreaProps: ScrollAreaProps = {
	viewportProps: { style: { isolation: "isolate" } },
};

// In a flex column of a limited height the table shrinks to the free height and
// its rows scroll under the column titles; elsewhere it is as tall as its rows.
// The first of the columns sticks to the left edge; row numbers scroll away
// sideways.
export function DataTable<Row>({
	columns,
	getRowKey,
	onRowClick,
	rowNumbers = false,
	rows,
}: DataTableProps<Row>) {
	const { colors } = themeToVars(useMantineTheme());
	const fontSize = useMatches({ base: "xs", sm: "sm" });
	const horizontalSpacing = useMatches({ base: "xs", sm: "sm" });
	// Both lines of the corner cell: the side one of the sticky column and the
	// bottom one of the sticky header, which are shadows of the same cell.
	const cornerStyle = {
		boxShadow: `1px 0 0 ${colors.defaultBorder}, inset 0 -1px 0 ${colors.defaultBorder}`,
	};
	return (
		<PageBlock
			display="flex"
			mih={0}
			p="xs"
			style={{ flexDirection: "column" }}
		>
			<Table.ScrollContainer
				minWidth="max-content"
				scrollAreaProps={scrollAreaProps}
			>
				<Table
					fz={fontSize}
					highlightOnHover
					horizontalSpacing={horizontalSpacing}
					stickyHeader
					verticalSpacing="xs"
				>
					<Table.Thead>
						<Table.Tr>
							{rowNumbers ? (
								// The smallest width: the column grows only to its content.
								<Table.Th ta="right" w={1}>
									#
								</Table.Th>
							) : null}
							{columns.map((column, index) => (
								<Table.Th
									aria-sort={column.ariaSort}
									className={index === 0 ? "sticky-column" : undefined}
									key={column.key}
									style={index === 0 ? cornerStyle : undefined}
									ta={column.textAlign}
								>
									{column.header}
								</Table.Th>
							))}
						</Table.Tr>
					</Table.Thead>
					<Table.Tbody>
						{rows.map((row, rowIndex) => (
							<Table.Tr
								key={getRowKey(row)}
								onClick={onRowClick ? () => onRowClick(row) : undefined}
								onKeyDown={
									onRowClick
										? (event) => {
												if (event.key === "Enter") onRowClick(row);
											}
										: undefined
								}
								role={onRowClick ? "link" : undefined}
								style={onRowClick ? { cursor: "pointer" } : undefined}
								tabIndex={onRowClick ? 0 : undefined}
							>
								{rowNumbers ? (
									<Table.Td c="dimmed" ta="right">
										{formatNumber(rowIndex + 1)}
									</Table.Td>
								) : null}
								{columns.map((column, index) => (
									<Table.Td
										className={index === 0 ? "sticky-column" : undefined}
										key={column.key}
										ta={column.textAlign}
									>
										{column.cell(row)}
									</Table.Td>
								))}
							</Table.Tr>
						))}
					</Table.Tbody>
				</Table>
			</Table.ScrollContainer>
		</PageBlock>
	);
}
