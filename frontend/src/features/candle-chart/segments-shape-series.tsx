import { LineSeries } from "lightweight-charts";

import { Series } from "@/components/lightweight-chart";
import { AxisPriceFormat } from "@/features/candle-chart/axis-price-format";
import { segmentsShapeSeriesOptions } from "@/features/candle-chart/config";
import type { ChartSegmentsShapeData } from "@/features/candle-chart/types";
import { useThemeColor } from "@/features/candle-chart/use-theme-color";

interface SegmentsShapeSeriesProps {
	shape: ChartSegmentsShapeData;
	unit: number;
}

// A segments shape in its pane, on the scale of its placement.
export function SegmentsShapeSeries({
	shape: { autoscaleInfoProvider, color, data, pane, placement, resolution },
	unit,
}: SegmentsShapeSeriesProps) {
	const themeColor = useThemeColor();
	return (
		<Series
			data={data}
			definition={LineSeries}
			options={{
				...segmentsShapeSeriesOptions[placement],
				...(autoscaleInfoProvider ? { autoscaleInfoProvider } : {}),
				color: themeColor(color),
			}}
			pane={pane}
			unit={unit}
		>
			{/* The axis takes its format from the lowest series of the pane. */}
			{placement === "pane" ? (
				<AxisPriceFormat resolution={resolution} />
			) : null}
		</Series>
	);
}
