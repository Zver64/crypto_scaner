import type {
	IChartApi,
	IPriceLine,
	ISeriesApi,
	SeriesType,
} from "lightweight-charts";
import { createContext, useContext } from "react";

export interface ChartLifecycle {
	readonly isRemoved: boolean;
	api(): IChartApi;
	generation(): number;
	applyPaneStretchFactors(factors: readonly number[]): void;
	// Forgets the applied factors, so the next application sets every pane's
	// factor again, such as after the user dragged a pane's height.
	forgetPaneStretchFactors(): void;
	destroy(): void;
	removeSeries(series: ISeriesApi<SeriesType>): void;
}

export interface SeriesLifecycle {
	readonly isRemoved: boolean;
	api(): ISeriesApi<SeriesType>;
	destroy(): void;
	removePriceLine(priceLine: IPriceLine): void;
}

export const ChartContext = createContext<ChartLifecycle | null>(null);
export const SeriesContext = createContext<SeriesLifecycle | null>(null);
const SeriesUnitContext = createContext(1);
export const SeriesUnitProvider = SeriesUnitContext.Provider;

export function useChartLifecycle(): ChartLifecycle {
	const lifecycle = useContext(ChartContext);
	if (lifecycle === null) {
		throw new Error("A Lightweight Charts series must be inside ChartCanvas");
	}
	return lifecycle;
}

// The unit of the scale of the series, for what is given to the library along
// with its data.
export function useSeriesUnit(): number {
	return useContext(SeriesUnitContext);
}

export function useSeriesLifecycle(): SeriesLifecycle {
	const lifecycle = useContext(SeriesContext);
	if (lifecycle === null) {
		throw new Error(
			"A series child must be inside a Lightweight Charts series",
		);
	}
	return lifecycle;
}
