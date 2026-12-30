import type { IRange } from "lightweight-charts";
import { useLayoutEffect, useRef, useState } from "react";

import {
	type ChartCanvasHandle,
	itemAt,
	itemCount,
	itemIndex,
	type SeriesItems,
} from "@/components/lightweight-chart";

interface ViewportOptions {
	barWidth: number;
	data: SeriesItems<{ time: number }>;
	hasMore: boolean;
	isLoadingMore: boolean;
	minVisibleBars: number;
	onLoadOlder(): void;
	threshold: number;
}

// Keep a logical viewport steady while data is prepended or appended. This is
// chart behavior, independent of the instrument and its candle interval. data
// must keep its reference until it changes, as chart-ready source data does.
export function useChartViewport({
	barWidth,
	data,
	hasMore,
	isLoadingMore,
	minVisibleBars,
	onLoadOlder,
	threshold,
}: ViewportOptions) {
	const chartRef = useRef<ChartCanvasHandle>(null);
	const [visibleRange, setVisibleRange] = useState<IRange<number> | null>(null);
	const chartInstanceRef = useRef<{
		handle: ChartCanvasHandle;
		generation: number;
	} | null>(null);
	const previousLengthRef = useRef(0);
	const previousFirstTimeRef = useRef<number | undefined>(undefined);
	const previousRangeRef = useRef<IRange<number> | null>(null);

	// The chart wrappers call the latest handlers, so they may change on every
	// render.
	const onBeforeDataChange = () => {
		const chartHandle = chartRef.current;
		previousRangeRef.current =
			chartHandle === null || previousLengthRef.current === 0
				? null
				: chartHandle.getVisibleLogicalRange();
	};
	const onVisibleLogicalRangeChange = (range: IRange<number> | null) => {
		setVisibleRange(range);
		if (range !== null && range.from < threshold && hasMore && !isLoadingMore) {
			onLoadOlder();
		}
	};

	useLayoutEffect(() => {
		const chartHandle = chartRef.current;
		const length = itemCount(data);
		if (chartHandle === null || length === 0) {
			if (length === 0) {
				previousLengthRef.current = 0;
				previousFirstTimeRef.current = undefined;
				previousRangeRef.current = null;
			}
			return;
		}
		const generation = chartHandle.generation();
		if (
			chartInstanceRef.current?.handle !== chartHandle ||
			chartInstanceRef.current.generation !== generation
		) {
			chartInstanceRef.current = { handle: chartHandle, generation };
			previousLengthRef.current = 0;
			previousFirstTimeRef.current = undefined;
			previousRangeRef.current = null;
		}
		const previousLength = previousLengthRef.current;
		const previousRange = previousRangeRef.current;
		previousRangeRef.current = null;
		if (previousLength === 0) {
			const visibleBars = Math.max(
				minVisibleBars,
				Math.floor(chartHandle.containerWidth() / barWidth),
			);
			chartHandle.setVisibleLogicalRange({
				from: Math.max(0, length - visibleBars),
				to: length - 1,
			});
		} else if (previousRange && length > previousLength) {
			const previousFirst = previousFirstTimeRef.current;
			const prepended =
				previousFirst === undefined
					? 0
					: Math.max(0, itemIndex(data, previousFirst));
			const appended = Math.max(0, length - previousLength - prepended);
			const followingLatest = previousRange.to >= previousLength - 1.5;
			const shift = prepended + (followingLatest ? appended : 0);
			chartHandle.setVisibleLogicalRange({
				from: previousRange.from + shift,
				to: previousRange.to + shift,
			});
		}
		previousLengthRef.current = length;
		previousFirstTimeRef.current = itemAt(data, 0)?.time;
	}, [barWidth, data, minVisibleBars]);

	return {
		chartRef,
		onBeforeDataChange,
		onVisibleLogicalRangeChange,
		visibleRange,
	};
}
