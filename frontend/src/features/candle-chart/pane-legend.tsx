import { SeriesLegend } from "@/components/lightweight-chart";
import { paneLegendStyle } from "@/features/candle-chart/config";
import type { ChartLegendGroup } from "@/features/candle-chart/types";
import { useThemeColor } from "@/features/candle-chart/use-theme-color";
import { legendText } from "@/features/candle-chart/utils";

interface PaneLegendProps {
	compact: boolean;
	groups: readonly ChartLegendGroup[];
}

// The legend of the indicators in a pane below the candles, drawn by the
// series it is inside to look like IndicatorLegend.
export function PaneLegend({ compact, groups }: PaneLegendProps) {
	const themeColor = useThemeColor();
	return (
		<SeriesLegend
			content={{
				groups: groups.map(({ items }) =>
					items.map((item) => ({
						color: themeColor(item.color),
						text: legendText(item),
					})),
				),
				style: paneLegendStyle[compact ? "compact" : "regular"],
			}}
		/>
	);
}
