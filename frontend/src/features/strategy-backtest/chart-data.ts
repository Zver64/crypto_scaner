import {
	type BacktestChart,
	CandleInterval,
	type StrategyBacktest,
} from "@/api/generated/models";
import type {
	PriceHistorySnapshot,
	PriceHistorySource,
} from "@/features/candle-chart";
import type { ChartTradeMarkers } from "@/features/candle-chart/types";
import {
	createChartSeriesData,
	createMarkerDataSelector,
} from "@/features/candle-chart/utils";
import { backtestMarkers } from "@/features/strategy-backtest/utils";

// Everything the chart of a completed run draws, created once per run.
export function createBacktestChart(backtest: StrategyBacktest) {
	return {
		intervals: backtest.charts.map(({ page }) => page.interval),
		source: createBacktestChartData(backtest.charts, backtestMarkers(backtest)),
	};
}

// All data belongs to the completed run. Scroll-back reveals older points
// from that snapshot, never fetching or subscribing to changing history.
export function createBacktestChartData(
	charts: readonly BacktestChart[],
	markers?: ChartTradeMarkers,
): PriceHistorySource {
	const listeners = new Set<() => void>();
	const pages = new Map<
		CandleInterval,
		{
			chart: BacktestChart;
			count: number;
			snapshot: PriceHistorySnapshot;
			selectMarkers?: ReturnType<typeof createMarkerDataSelector>;
		}
	>();
	const snapshot = (
		chart: BacktestChart,
		count: number,
		selectMarkers?: ReturnType<typeof createMarkerDataSelector>,
		previous?: PriceHistorySnapshot,
	): PriceHistorySnapshot => {
		const { interval } = chart.page;
		const candles = chart.page.candles.slice(-count);
		const { panes, shapes } = chart.page;
		// The run is over, so all of it is history.
		const series = createChartSeriesData(
			{ history: { candles, panes, shapes } },
			interval,
			previous?.series,
		);
		return {
			candleCount: candles.length,
			currentPrice: candles.at(-1)?.close,
			series,
			markers: selectMarkers?.(series.candles.history),
			connection: "disconnected",
			freshness: "fresh",
			hasMore: candles.length < chart.page.candles.length,
			isLoading: false,
			isLoadingMore: false,
		};
	};
	for (const chart of charts) {
		const selectMarkers =
			markers && createMarkerDataSelector(markers, chart.page.interval);
		pages.set(chart.page.interval, {
			chart,
			count: 200,
			snapshot: snapshot(chart, 200, selectMarkers),
			selectMarkers,
		});
	}
	const empty: PriceHistorySnapshot = {
		candleCount: 0,
		series: createChartSeriesData(
			{ history: { candles: [], panes: [], shapes: [] } },
			CandleInterval["1h"],
		),
		connection: "disconnected",
		freshness: "fresh",
		hasMore: false,
		isLoading: false,
		isLoadingMore: false,
	};
	return {
		getSnapshot: (interval) => pages.get(interval)?.snapshot ?? empty,
		subscribe(listener) {
			listeners.add(listener);
			return () => {
				listeners.delete(listener);
			};
		},
		show() {},
		loadOlder(interval) {
			const page = pages.get(interval);
			if (!page?.snapshot.hasMore) return;
			page.count += 200;
			page.snapshot = snapshot(
				page.chart,
				page.count,
				page.selectMarkers,
				page.snapshot,
			);
			for (const listener of listeners) listener();
		},
	};
}
