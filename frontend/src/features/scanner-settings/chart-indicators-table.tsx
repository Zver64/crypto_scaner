import { Loader, Table, Text } from "@mantine/core";

import {
	candleIntervals,
	chartIntervals,
} from "@/features/candle-chart/intervals";
import { ChartIndicatorsRow } from "@/features/scanner-settings/chart-indicators-row";
import { useScannerIndicators } from "@/features/scanner-settings/use-scanner-indicators";

// The configured indicators in display order with the intervals whose charts
// draw them.
export function ChartIndicatorsTable() {
	const indicators = useScannerIndicators();
	if (indicators.isPending) {
		return <Loader aria-label="Loading indicators" display="block" m="md" />;
	}
	if (indicators.isLoadingError) {
		return (
			<Text c="red" p="md" size="sm">
				Indicators could not be loaded.
			</Text>
		);
	}
	if (indicators.data.length === 0) {
		return (
			<Text c="dimmed" p="md" size="sm">
				No indicators are configured.
			</Text>
		);
	}
	return (
		<Table stickyHeader>
			<Table.Thead>
				<Table.Tr>
					<Table.Th />
					{chartIntervals.map((interval) => (
						<Table.Th key={interval} ta="center">
							{candleIntervals[interval].letter}
						</Table.Th>
					))}
				</Table.Tr>
			</Table.Thead>
			<Table.Tbody>
				{indicators.data.map((indicator) => (
					<ChartIndicatorsRow indicator={indicator} key={indicator.id} />
				))}
			</Table.Tbody>
		</Table>
	);
}
