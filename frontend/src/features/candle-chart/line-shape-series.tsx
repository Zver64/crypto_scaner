import { useComputedColorScheme } from "@mantine/core";
import { LineSeries } from "lightweight-charts";
import type { ReactNode } from "react";

import { PriceLine, Series } from "@/components/lightweight-chart";
import { AxisPriceFormat } from "@/features/candle-chart/axis-price-format";
import {
	lineShapeSeriesOptions,
	paneIndicatorLevelOptions,
	paneIndicatorPriceScaleOptions,
} from "@/features/candle-chart/config";
import type { ChartLineShapeData } from "@/features/candle-chart/types";
import { useThemeColor } from "@/features/candle-chart/use-theme-color";
import { lineSeriesData } from "@/features/candle-chart/utils";

interface LineShapeSeriesProps {
	// What else the series draws, such as the legend of its pane.
	children?: ReactNode;
	shape: ChartLineShapeData;
	unit: number;
}

// A line shape in its pane, on the scale of its placement, with the levels of
// its pane when it draws them.
export function LineShapeSeries({
	children,
	shape,
	unit,
}: LineShapeSeriesProps) {
	const levelOptions =
		paneIndicatorLevelOptions[useComputedColorScheme("dark")];
	const themeColor = useThemeColor();
	const {
		autoscaleInfoProvider,
		color,
		data,
		levels,
		pane,
		placement,
		resolution,
	} = shape;
	return (
		<Series
			data={{
				end: lineSeriesData(data.end, themeColor),
				history: lineSeriesData(data.history, themeColor),
			}}
			definition={LineSeries}
			options={{
				...lineShapeSeriesOptions[placement],
				...(autoscaleInfoProvider ? { autoscaleInfoProvider } : {}),
				color: themeColor(color),
			}}
			pane={pane}
			priceScale={
				placement === "pane" ? paneIndicatorPriceScaleOptions : undefined
			}
			unit={unit}
		>
			{/* Volume lines keep the format of the volume bars. */}
			{placement === "volume" ? null : (
				<AxisPriceFormat resolution={resolution} />
			)}
			{levels.map(({ value }) => (
				<PriceLine key={value} options={{ ...levelOptions, price: value }} />
			))}
			{children}
		</Series>
	);
}
