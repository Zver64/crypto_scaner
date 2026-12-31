import { Flex } from "@mantine/core";

import { legendGaps } from "@/features/candle-chart/config";
import { IndicatorLegendGroup } from "@/features/candle-chart/indicator-legend-group";
import type { ChartLegendGroup } from "@/features/candle-chart/types";

interface IndicatorLegendProps {
	groups: readonly ChartLegendGroup[];
}

// Titles and values of the indicators in the candle pane, below the OHLC
// readout over the chart, a little apart by indicator.
export function IndicatorLegend({ groups }: IndicatorLegendProps) {
	return (
		<Flex columnGap={legendGaps.group} rowGap={legendGaps.groupRow} wrap="wrap">
			{groups.map(({ indicator, items }) => (
				<IndicatorLegendGroup items={items} key={indicator} />
			))}
		</Flex>
	);
}
