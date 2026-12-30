import { describe, expect, it } from "vitest";

import type { BacktestChart } from "@/api/generated/models";
import { createBacktestChartData } from "@/features/strategy-backtest/chart-data";

function chart(interval: "1h" | "1d", length: number): BacktestChart {
	const step = interval === "1h" ? 3_600_000 : 86_400_000;
	const candles = Array.from({ length }, (_, i) => ({
		open_time: new Date(Date.UTC(2025, 0, 1) + i * step).toISOString(),
		close_time: new Date(
			Date.UTC(2025, 0, 1) + (i + 1) * step - 1,
		).toISOString(),
		quote_asset_volume: 100,
		trade_count: 10,
		open: i,
		high: i + 1,
		low: i - 1,
		close: i,
		volume: 10,
	}));
	return {
		page: {
			symbol: "BTCUSDT",
			interval,
			candles,
			has_more: false,
			shapes: [
				{
					kind: "line",
					id: "rsi",
					indicator: "0",
					placement: "pane",
					pane: "rsi",
					title: "RSI",
					color: "blue.5",
					points: candles.map((c) => ({ time: c.open_time, value: c.close })),
				},
			],
			panes: [{ key: "rsi", scale: { levels: [] } }],
		},
	};
}

describe("backtest snapshot source", () => {
	it("scrolls to the beginning beyond 2000 candles, keeping lines aligned and intervals independent", () => {
		const hourly = chart("1h", 2501);
		const daily = chart("1d", 40);
		const source = createBacktestChartData([hourly, daily]);
		let changes = 0;
		const unsubscribe = source.subscribe(() => {
			changes++;
		});
		source.show("1h");
		const day = source.getSnapshot("1d");
		const initial = source.getSnapshot("1h");
		expect(initial.currentPrice).toBe(hourly.page.candles.at(-1)?.close);
		expect(initial.candleCount).toBeLessThan(hourly.page.candles.length);
		while (source.getSnapshot("1h").hasMore) source.loadOlder("1h");
		const full = source.getSnapshot("1h");
		expect(full.candleCount).toBe(hourly.page.candles.length);
		const [rsi] = full.series.shapes;
		expect(
			rsi?.kind === "line"
				? [...rsi.data.history, ...rsi.data.end].map((slot) =>
						"value" in slot ? slot.value : undefined,
					)
				: undefined,
		).toEqual(hourly.page.candles.map((c) => c.close));
		// The panes keep their autoscale while older candles are revealed.
		expect(full.series.panes).toHaveLength(1);
		expect(full.series.panes[0]).toBe(initial.series.panes[0]);
		expect(source.getSnapshot("1d")).toBe(day);
		expect(initial.candleCount).toBeLessThan(full.candleCount);
		expect(changes).toBeGreaterThan(0);
		const completed = changes;
		source.loadOlder("1h");
		expect(changes).toBe(completed);
		expect(source.getSnapshot("1h")).toBe(full);
		unsubscribe();
	});
	it("handles an empty run without loading or claiming older history", () => {
		const source = createBacktestChartData([]);
		expect(source.getSnapshot("1h")).toMatchObject({
			candleCount: 0,
			series: { candles: { end: [], history: [] }, panes: [], shapes: [] },
			isLoading: false,
			hasMore: false,
		});
		source.loadOlder("1h");
		expect(source.getSnapshot("1h").candleCount).toBe(0);
	});
});
