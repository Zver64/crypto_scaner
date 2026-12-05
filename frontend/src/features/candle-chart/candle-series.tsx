import { useComputedColorScheme } from "@mantine/core";
import { CandlestickSeries, type IRange } from "lightweight-charts";

import { Series, SeriesMarkers } from "@/components/lightweight-chart";
import { AxisPriceFormat } from "@/features/candle-chart/axis-price-format";
import {
	candlePriceScaleOptions,
	candleSeriesOptions,
	minMaxMarkerOptions,
} from "@/features/candle-chart/config";
import { MinMaxPriceLines } from "@/features/candle-chart/min-max-price-lines";
import { PriceLevelLines } from "@/features/candle-chart/price-level-lines";
import { PriceMeasure } from "@/features/candle-chart/price-measure";
import type {
	ChartCandle,
	ChartCandleSlot,
	ChartMarker,
	ChartPriceLevels,
	ValueResolution,
} from "@/features/candle-chart/types";
import {
	getVisibleMinMax,
	isChartCandle,
	withMinMaxMarkers,
} from "@/features/candle-chart/utils";

interface CandleSeriesProps {
	// The close of the latest candle, which colors the price level steps.
	currentPrice?: number;
	data: readonly ChartCandleSlot[];
	markers?: readonly ChartMarker[];
	// The price measuring tool is selected.
	measureArmed: boolean;
	onMeasureDisarm(): void;
	priceLevels?: ChartPriceLevels;
	priceResolution: ValueResolution;
	onActiveCandleChange(candle: ChartCandle | null): void;
	visibleRange: IRange<number> | null;
}

export function CandleSeries({
	currentPrice,
	data,
	markers,
	measureArmed,
	onActiveCandleChange,
	onMeasureDisarm,
	priceLevels,
	priceResolution,
	visibleRange,
}: CandleSeriesProps) {
	const minMax = getVisibleMinMax(data, visibleRange);
	const markerOptions = minMaxMarkerOptions[useComputedColorScheme("dark")];
	const shownMarkers = minMax
		? withMinMaxMarkers(
				markers,
				minMax,
				markerOptions,
				priceResolution.fractionDigits,
			)
		: markers;
	// The levels are colored by the current price, so they wait for a candle.
	const shownLevels = currentPrice === undefined ? undefined : priceLevels;
	return (
		<Series
			data={data}
			definition={CandlestickSeries}
			onCrosshairMove={(value) =>
				onActiveCandleChange(isChartCandle(value) ? value : null)
			}
			options={{
				...candleSeriesOptions,
				// Present even when undefined, so removed levels reset the autoscale.
				autoscaleInfoProvider: shownLevels?.autoscaleInfoProvider,
			}}
			priceScale={candlePriceScaleOptions}
		>
			<AxisPriceFormat resolution={priceResolution} />
			{minMax ? (
				<MinMaxPriceLines max={minMax.max.price} min={minMax.min.price} />
			) : null}
			{shownLevels && currentPrice !== undefined ? (
				<PriceLevelLines
					currentPrice={currentPrice}
					levels={shownLevels.levels}
				/>
			) : null}
			{shownMarkers ? <SeriesMarkers markers={shownMarkers} /> : null}
			<PriceMeasure armed={measureArmed} onDisarm={onMeasureDisarm} />
		</Series>
	);
}
