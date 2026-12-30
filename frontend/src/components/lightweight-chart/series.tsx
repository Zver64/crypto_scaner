import type {
	DeepPartial,
	PriceScaleOptions,
	SeriesDataItemTypeMap,
	SeriesDefinition,
	SeriesPartialOptionsMap,
	SeriesType,
	Time,
} from "lightweight-charts";
import type { ReactNode } from "react";

import { SeriesContext } from "@/components/lightweight-chart/context";
import type { SeriesItems } from "@/components/lightweight-chart/types";
import { useSeries } from "@/components/lightweight-chart/use-series";

interface SeriesProps<T extends SeriesType> {
	children?: ReactNode;
	// The history is compared by reference, then by value only when a new array
	// arrives: large data should come from a boundary that creates a new history
	// only when it changes. The end, options and the price scale are compared by
	// value.
	data: SeriesItems<SeriesDataItemTypeMap<Time>[T]>;
	definition: SeriesDefinition<T>;
	onBeforeDataChange?(): void;
	onCrosshairMove?(value: SeriesDataItemTypeMap<Time>[T] | undefined): void;
	options: SeriesPartialOptionsMap[T];
	pane?: number;
	priceScale?: DeepPartial<PriceScaleOptions>;
}

export function Series<T extends SeriesType>({
	children,
	pane = 0,
	...options
}: SeriesProps<T>) {
	const context = useSeries({ ...options, pane });
	return (
		<SeriesContext.Provider value={context}>{children}</SeriesContext.Provider>
	);
}
