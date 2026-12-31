import { Flex, Text } from "@mantine/core";

import { chartFontSize, legendGaps } from "@/features/candle-chart/config";
import type { ChartLegendItem } from "@/features/candle-chart/types";
import { useThemeColor } from "@/features/candle-chart/use-theme-color";
import { legendText } from "@/features/candle-chart/utils";

interface IndicatorLegendGroupProps {
	items: readonly ChartLegendItem[];
}

// The legend entries of one indicator, close together.
export function IndicatorLegendGroup({ items }: IndicatorLegendGroupProps) {
	const themeColor = useThemeColor();
	return (
		<Flex columnGap={legendGaps.entry} rowGap={0} wrap="wrap">
			{items.map(({ color, key, title, value }) => (
				<Text
					c={themeColor(color)}
					ff="monospace"
					// The size of the chart's own text.
					fz={{ base: chartFontSize.compact, sm: chartFontSize.regular }}
					key={key}
					size="xs"
					style={{ whiteSpace: "nowrap" }}
				>
					{legendText({ title, value })}
				</Text>
			))}
		</Flex>
	);
}
