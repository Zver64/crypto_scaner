import { CandlestickSeries, type IRange } from "lightweight-charts";

import {
	Series,
	type SeriesItems,
	SeriesMarkers,
} from "@/components/lightweight-chart";
import { AxisPriceFormat } from "@/features/candle-chart/axis-price-format";
import {
	candlePriceScaleOptions,
	candleSeriesOptions,
} from "@/features/candle-chart/config";
import { MinMaxMarkers } from "@/features/candle-chart/min-max-markers";
import { MinMaxPriceLines } from "@/features/candle-chart/min-max-price-lines";
import { PriceLevelLines } from "@/features/candle-chart/price-level-lines";
import { PriceMeasure } from "@/features/candle-chart/price-measure";
import type {
	ChartCandle,
	ChartCandleSlot,
	ChartMarker,
	ValueResolution,
} from "@/features/candle-chart/types";
import { getVisibleMinMax, isChartCandle } from "@/features/candle-chart/utils";

interface CandleSeriesProps {
	// The close of the latest candle, which colors the price level steps.
	currentPrice?: number;
	data: SeriesItems<ChartCandleSlot>;
	markers?: readonly ChartMarker[];
	// The price measuring tool is selected.
	measureArmed: boolean;
	onMeasureDisarm(): void;
	priceLevels?: readonly number[];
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
	return (
		<Series
			data={data}
			definition={CandlestickSeries}
			onCrosshairMove={(value) =>
				onActiveCandleChange(isChartCandle(value) ? value : null)
			}
			options={candleSeriesOptions}
			priceScale={candlePriceScaleOptions}
		>
			<AxisPriceFormat resolution={priceResolution} />
			{minMax ? (
				<MinMaxPriceLines max={minMax.max.price} min={minMax.min.price} />
			) : null}
			{/* The levels are colored by the current price, so they wait for a candle. */}
			{priceLevels && currentPrice !== undefined ? (
				<PriceLevelLines currentPrice={currentPrice} levels={priceLevels} />
			) : null}
			{minMax ? (
				<MinMaxMarkers
					fractionDigits={priceResolution.fractionDigits}
					markers={markers}
					maxPrice={minMax.max.price}
					maxTime={minMax.max.time}
					minPrice={minMax.min.price}
					minTime={minMax.min.time}
				/>
			) : markers ? (
				<SeriesMarkers markers={markers} />
			) : null}
			<PriceMeasure armed={measureArmed} onDisarm={onMeasureDisarm} />
		</Series>
	);
}
