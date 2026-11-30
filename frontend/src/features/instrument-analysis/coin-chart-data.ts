import { CandleInterval } from "@/api/generated/models";
import { LiveCandlesClient } from "@/api/live-candles";
import { getSessionToken, invalidateSessionToken } from "@/api/session";
import type {
	PriceComparison,
	PriceHistorySnapshot,
	PriceHistorySource,
} from "@/features/candle-chart";
import {
	chartIntervals,
	defaultChartInterval,
} from "@/features/candle-chart/intervals";
import type { ChartLineData } from "@/features/candle-chart/types";
import {
	createChartSeriesData,
	createComparisonLine,
	valueResolution,
} from "@/features/candle-chart/utils";
import {
	type ChartCatalogs,
	createLiveStore,
	type LiveCandlesState,
} from "@/features/instrument-analysis/live-candle-store";

// A line missing from a snapshot, such as one still loading, draws nothing.
const emptyChartLine: ChartLineData = {
	data: [],
	resolution: valueResolution([]),
};

// The live candles of a coin page, which starts and stops the stream whether
// or not the chart is shown; the chart selects the interval and loads older
// candles. The source also reports the current price for blocks outside the
// chart: the close of the live candle of the interval streamed.
export interface CoinChartData extends PriceHistorySource {
	start(): void;
	stop(): void;
	// The indicator catalogs add the indicators of each interval to its
	// subscription; until they arrive, the candles stream without indicators.
	setCatalogs(catalogs: ChartCatalogs): void;
	getCurrentPrice(): number | undefined;
	// Bitcoin's price to compare the coin with; absent on Bitcoin's own chart.
	comparison?: PriceComparison;
}

const initialLimit = 200;
const maxLimit = 2000;
const comparisonSymbol = "BTCUSDT";
const comparisonLabel = "BTC";
// The backend owns each chart range: it sends a full snapshot whenever closed
// history or the range changes and a tail update for the current candle. Only
// the interval on screen, the chart's default one until the chart selects
// another, is subscribed; others keep their last chart as stale. While the
// comparison is enabled, its candles are subscribed on the same connection
// with the interval and range of the coin.
export function createCoinChartData(
	symbol: string,
	// Checks the session after a failed handshake, through the current user.
	checkSession: () => Promise<unknown>,
): CoinChartData {
	const upper = symbol.toUpperCase();
	let catalogs: ChartCatalogs | undefined;
	let connection: LiveCandlesClient | undefined;
	const live = createLiveStore(upper, (interval) =>
		connection?.resync(upper, interval),
	);
	const compared =
		upper === comparisonSymbol
			? undefined
			: createLiveStore(comparisonSymbol, (interval) =>
					connection?.resync(comparisonSymbol, interval),
				);
	let comparing = false;
	// The line of the last coin slots and comparison chart it was read for.
	let comparisonLine:
		| { slots: unknown; chart: unknown; line: ChartLineData }
		| undefined;
	const listeners = new Set<() => void>();
	const notify = () => {
		for (const listener of listeners) listener();
	};
	const subscribe = (listener: () => void) => {
		listeners.add(listener);
		return () => {
			listeners.delete(listener);
		};
	};
	const setConnection = (next: LiveCandlesState["connection"]) => {
		live.connection(next);
		compared?.connection(next);
	};
	type IntervalState = {
		limit: number;
		loadingMore: boolean;
		input?: LiveCandlesState;
		snapshot?: PriceHistorySnapshot;
	};
	const intervals = new Map<CandleInterval, IntervalState>(
		chartIntervals.map((interval) => [
			interval,
			{ limit: initialLimit, loadingMore: false },
		]),
	);
	let unsubscribeLive: (() => void) | undefined;
	let shown: CandleInterval = defaultChartInterval;
	const subscriptions = () => {
		const limit = intervals.get(shown)?.limit ?? initialLimit;
		return [
			{
				symbol: upper,
				interval: shown,
				limit,
				indicators:
					catalogs?.[shown].items.map(({ parameters, type }) => ({
						parameters,
						type,
					})) ?? [],
			},
			...(comparing
				? [{ symbol: comparisonSymbol, interval: shown, limit }]
				: []),
		];
	};
	const recompute = (interval: CandleInterval, force = false) => {
		const current = intervals.get(interval);
		if (!current) return;
		const state = live.getSnapshot(interval);
		if (!force && current.input === state) return;
		// Connection and freshness changes keep the chart, and with it the
		// chart-ready series, so the chart redraws only for new data. Before
		// the first chart, the panes of the catalog give the chart its height.
		const series =
			current.snapshot && current.input?.chart === state.chart
				? current.snapshot.series
				: createChartSeriesData(
						state.chart?.candles ?? [],
						state.chart ?? {
							panes: catalogs?.[interval].panes ?? [],
							shapes: [],
						},
						interval,
						current.snapshot?.series,
					);
		current.input = state;
		const closed = state.chart?.candles.length ?? 0;
		if (
			current.loadingMore &&
			(state.error ||
				(state.chart && (!state.chart.has_more || closed >= current.limit)))
		)
			current.loadingMore = false;
		current.snapshot = {
			candles: state.chart?.candles ?? [],
			series,
			connection: state.connection,
			freshness: state.freshness,
			error: state.error,
			isLoading: !state.chart && !state.error,
			isLoadingMore: current.loadingMore,
			hasMore: Boolean(state.chart?.has_more) && current.limit < maxLimit,
		};
		notify();
	};
	const comparison: PriceComparison | undefined = compared && {
		label: comparisonLabel,
		getLine(interval) {
			const selected = chartIntervals.find((item) => item === interval);
			const slots =
				selected && intervals.get(selected)?.snapshot?.series.candles;
			const chart = selected && compared.getSnapshot(selected).chart;
			if (!comparing || !slots || !chart) return emptyChartLine;
			if (comparisonLine?.slots !== slots || comparisonLine.chart !== chart) {
				comparisonLine = {
					slots,
					chart,
					line: createComparisonLine(slots, chart.candles),
				};
			}
			return comparisonLine.line;
		},
		subscribe,
		setEnabled(enabled) {
			if (comparing === enabled) return;
			comparing = enabled;
			connection?.setSubscriptions(subscriptions());
			notify();
		},
	};
	for (const interval of chartIntervals) recompute(interval, true);
	return {
		comparison,
		getSnapshot(interval) {
			const selected = chartIntervals.find((item) => item === interval);
			return (selected && intervals.get(selected)?.snapshot) ?? emptySnapshot;
		},
		getCurrentPrice() {
			return intervals.get(shown)?.snapshot?.candles.at(-1)?.close;
		},
		subscribe,
		start() {
			if (connection) return;
			setConnection("connecting");
			const unsubscribeCoin = live.subscribe(() => {
				for (const interval of chartIntervals) recompute(interval);
			});
			const unsubscribeCompared = compared?.subscribe(notify);
			unsubscribeLive = () => {
				unsubscribeCoin();
				unsubscribeCompared?.();
			};
			connection = new LiveCandlesClient({
				getToken: getSessionToken,
				invalidateToken: invalidateSessionToken,
				checkSession,
				onConnectionChange: setConnection,
				onMessage(message) {
					live.message(message);
					compared?.message(message);
				},
			});
			connection.setSubscriptions(subscriptions());
			connection.connect();
		},
		stop() {
			connection?.disconnect();
			connection = undefined;
			setConnection("disconnected");
			unsubscribeLive?.();
			unsubscribeLive = undefined;
			for (const [interval, current] of intervals) {
				current.loadingMore = false;
				recompute(interval, true);
			}
		},
		setCatalogs(next) {
			if (catalogs === next) return;
			catalogs = next;
			connection?.setSubscriptions(subscriptions());
			// Intervals without a chart yet drop their series, so that they take
			// their panes from the catalogs.
			for (const [interval, current] of intervals) {
				if (!current.input?.chart) current.snapshot = undefined;
				recompute(interval, true);
			}
		},
		show(interval) {
			const selected = chartIntervals.find((item) => item === interval);
			if (!selected || selected === shown) return;
			shown = selected;
			connection?.setSubscriptions(subscriptions());
		},
		loadOlder(interval) {
			const selected = chartIntervals.find((item) => item === interval);
			const current = selected && intervals.get(selected);
			if (
				!selected ||
				selected !== shown ||
				!current ||
				!current.snapshot?.hasMore ||
				current.loadingMore ||
				!connection
			)
				return;
			current.limit = Math.min(maxLimit, current.limit + initialLimit);
			current.loadingMore = true;
			// Subscribing with a larger range makes the backend recalculate the
			// indicators over the whole extended range and send a new snapshot.
			connection.setSubscriptions(subscriptions());
			recompute(selected, true);
		},
	};
}

const emptySnapshot: PriceHistorySnapshot = {
	candles: [],
	series: createChartSeriesData([], undefined, CandleInterval["1h"]),
	connection: "connecting",
	freshness: "waiting",
	isLoading: true,
	isLoadingMore: false,
	hasMore: false,
};
