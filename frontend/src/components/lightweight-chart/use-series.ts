import equal from "fast-deep-equal";
import type {
	DeepPartial,
	IPriceLine,
	ISeriesApi,
	PriceScaleOptions,
	SeriesDataItemTypeMap,
	SeriesDefinition,
	SeriesPartialOptionsMap,
	SeriesType,
	Time,
} from "lightweight-charts";
import { useLayoutEffect, useRef, useState } from "react";

import {
	type SeriesLifecycle,
	useChartLifecycle,
} from "@/components/lightweight-chart/context";
import type {
	ItemsInUnit,
	SeriesItems,
} from "@/components/lightweight-chart/types";
import {
	mapItemValues,
	optionsInUnit,
	seriesItems,
	seriesUpdates,
} from "@/components/lightweight-chart/utils";

interface UseSeriesOptions<T extends SeriesType> {
	data: SeriesItems<SeriesDataItemTypeMap<Time>[T]>;
	definition: SeriesDefinition<T>;
	onBeforeDataChange?(): void;
	onCrosshairMove?(value: SeriesDataItemTypeMap<Time>[T] | undefined): void;
	options: SeriesPartialOptionsMap[T];
	pane: number;
	priceScale?: DeepPartial<PriceScaleOptions>;
	unit: number;
}

interface SeriesBinding<T extends SeriesType> {
	context: SeriesLifecycle;
	series(): ISeriesApi<T>;
}

export function useSeries<T extends SeriesType>({
	data,
	definition,
	onBeforeDataChange,
	onCrosshairMove,
	options,
	pane,
	priceScale,
	unit,
}: UseSeriesOptions<T>): SeriesLifecycle {
	const parent = useChartLifecycle();
	const definitionRef = useRef(definition);
	// The options, unit and pane the series has: it is created with them and
	// applies only options that differ by value, so callers may build them on
	// every render.
	const optionsRef = useRef(options);
	const unitRef = useRef(unit);
	const paneRef = useRef(pane);
	const beforeDataChangeRef = useRef(onBeforeDataChange);
	const crosshairRef = useRef(onCrosshairMove);
	const hasCrosshairHandler = onCrosshairMove !== undefined;
	useLayoutEffect(() => {
		definitionRef.current = definition;
		beforeDataChangeRef.current = onBeforeDataChange;
		crosshairRef.current = onCrosshairMove;
	});

	const [binding] = useState((): SeriesBinding<T> => {
		let seriesApi: ISeriesApi<T> | null = null;
		let isRemoved = false;
		const series = () => {
			if (seriesApi === null) {
				isRemoved = false;
				seriesApi = parent
					.api()
					.addSeries(
						definitionRef.current,
						optionsInUnit(optionsRef.current, unitRef.current),
						paneRef.current,
					);
			}
			return seriesApi;
		};
		const context: SeriesLifecycle = {
			get isRemoved() {
				return isRemoved;
			},
			api: () => series() as unknown as ISeriesApi<SeriesType>,
			destroy() {
				isRemoved = true;
				const current = seriesApi;
				seriesApi = null;
				if (current !== null && !parent.isRemoved) {
					parent.removeSeries(current as unknown as ISeriesApi<SeriesType>);
				}
			},
			removePriceLine(priceLine: IPriceLine) {
				if (seriesApi !== null && !isRemoved && !parent.isRemoved) {
					seriesApi.removePriceLine(priceLine);
				}
			},
		};
		return { context, series };
	});

	// Data and price scale options applied to the current series; a recreated
	// series starts empty and with the default price scale.
	const appliedDataRef = useRef<ItemsInUnit<SeriesDataItemTypeMap<Time>[T]>>({
		items: seriesItems([]),
		unit: 1,
	});
	const appliedPriceScaleRef =
		useRef<DeepPartial<PriceScaleOptions>>(undefined);
	useLayoutEffect(() => {
		binding.series();
		return () => {
			binding.context.destroy();
			appliedDataRef.current = { items: seriesItems([]), unit: 1 };
			appliedPriceScaleRef.current = undefined;
		};
	}, [binding]);

	useLayoutEffect(() => {
		const previousUnit = unitRef.current;
		if (previousUnit === unit && equal(optionsRef.current, options)) return;
		optionsRef.current = options;
		unitRef.current = unit;
		// A series that also moves to another pane leaves the scale as it is.
		if (previousUnit !== unit && paneRef.current === pane) {
			convertManualRange(binding.context.api(), previousUnit / unit);
		}
		binding.series().applyOptions(optionsInUnit(options, unit));
	});

	// Data is compared by reference first: the data boundary creates a new
	// history only when it changes, so a live tick compares and updates only the
	// end, whatever the length of the loaded history. In a new unit all of it is
	// set again: every series of the scale does it in the same commit, before
	// the library draws the next frame.
	useLayoutEffect(() => {
		const applied = appliedDataRef.current;
		if (
			applied.items.history === data.history &&
			applied.items.end === data.end &&
			applied.unit === unit
		)
			return;
		beforeDataChangeRef.current?.();
		const next = { items: data, unit };
		appliedDataRef.current = next;
		const updates = seriesUpdates(applied, next);
		// A copy, since the library adds a property to the item it receives,
		// which would make it differ from an equal new one.
		const inUnit = (item: SeriesDataItemTypeMap<Time>[T]) =>
			mapItemValues(item, (value) => value / unit);
		if (updates === null) {
			binding.series().setData([...data.history, ...data.end].map(inUnit));
			return;
		}
		for (const { historical, item } of updates) {
			binding.series().update(inUnit(item), historical);
		}
	});

	useLayoutEffect(() => {
		const series = binding.series();
		if (paneRef.current !== pane) {
			paneRef.current = pane;
			series.moveToPane(pane);
		}
		if (
			priceScale !== undefined &&
			!equal(appliedPriceScaleRef.current, priceScale)
		) {
			appliedPriceScaleRef.current = priceScale;
			series.priceScale().applyOptions(priceScale);
		}
	});

	useLayoutEffect(() => {
		if (!hasCrosshairHandler) return;
		const chart = parent.api();
		const handleCrosshairMove: Parameters<
			typeof chart.subscribeCrosshairMove
		>[0] = (parameter) => {
			const value = parameter.seriesData.get(binding.series()) as
				| SeriesDataItemTypeMap<Time>[T]
				| undefined;
			crosshairRef.current?.(
				value && mapItemValues(value, (item) => item * unitRef.current),
			);
		};
		chart.subscribeCrosshairMove(handleCrosshairMove);
		return () => {
			if (!parent.isRemoved) {
				chart.unsubscribeCrosshairMove(handleCrosshairMove);
			}
		};
	}, [binding, hasCrosshairHandler, parent]);

	return binding.context;
}

// Keeps what the user sees on a scale they dragged when its unit changes; a
// scale that fits its data finds the new range itself. The first series on the
// scale converts the range for all of them.
function convertManualRange(series: ISeriesApi<SeriesType>, factor: number) {
	const scale = series.priceScale();
	if (scale.options().autoScale) return;
	const { priceScaleId } = series.options();
	const first = series
		.getPane()
		.getSeries()
		.find((other) => other.options().priceScaleId === priceScaleId);
	const range = scale.getVisibleRange();
	if (first !== series || range === null) return;
	scale.setVisibleRange({ from: range.from * factor, to: range.to * factor });
}
