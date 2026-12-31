import { Center, Checkbox, Table } from "@mantine/core";

import type { ScannerIndicator } from "@/api/generated/models";
import { chartIntervals } from "@/features/candle-chart/intervals";
import { periodOrder } from "@/features/scanner-settings/constants";
import { useSaveScannerIndicator } from "@/features/scanner-settings/use-save-scanner-indicator";
import {
	chartIntervalUpdate,
	shownIntervals,
} from "@/features/scanner-settings/utils";

interface ChartIndicatorsRowProps {
	indicator: ScannerIndicator;
}

// The intervals whose charts draw one indicator; a click saves at once.
export function ChartIndicatorsRow({ indicator }: ChartIndicatorsRowProps) {
	const update = useSaveScannerIndicator(indicator);
	// Pending values are local to this row and fall back on failure.
	const { periods } = update.isPending ? update.variables.data : indicator;
	const shown = shownIntervals(periods, "show_in_chart");
	return (
		<Table.Tr>
			<Table.Td style={{ overflowWrap: "anywhere" }}>
				{indicator.title}
			</Table.Td>
			{chartIntervals.map((interval) => (
				<Table.Td key={interval}>
					<Center>
						<Checkbox
							checked={shown.includes(interval)}
							disabled={update.isPending}
							onChange={(event) =>
								update.mutate({
									data: chartIntervalUpdate(
										indicator,
										interval,
										event.currentTarget.checked,
										periodOrder,
									),
									indicatorId: indicator.id,
								})
							}
						/>
					</Center>
				</Table.Td>
			))}
		</Table.Tr>
	);
}
