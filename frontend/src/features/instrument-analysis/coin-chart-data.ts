import { CandleInterval } from "@/api/generated/models";
import { LiveCandlesClient } from "@/api/live-candles";
import { getSessionToken, invalidateSessionToken } from "@/api/session";
import { seriesItems } from "@/components/lightweight-chart";
import type {
	PriceComparison,
	PriceHistorySnapshot,
	PriceHistorySource,
} from "@/features/candle-chart";
import {
	candleIntervals,
	chartIntervals,
	defaultChartInterval,
} from "@/features/candle-chart/intervals";
import type { ChartLineData } from "@/features/candle-chart/types";
import {
	createChartSeriesData,
	createComparisonLineSelector,
	valueResolution,
} from "@/features/candle-chart/utils";
import {
	type ChartCatalogs,
	createLiveStore,
	type LiveCandlesState,
} from "@/features/instrument-analysis/live-candle-store";
import { utcUnitsBetween } from "@/utils/date-time-format";

// A line missing from a snapshot, such as one still loading, draws nothing.
const emptyChartLine: ChartLineData = {
	data: seriesItems([]),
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

// The candles a chart opens with and every scroll back adds.
const limitStep = 200;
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
	const selectComparisonLine = createComparisonLineSelector();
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
			{ limit: limitStep, loadingMore: false },
		]),
	);
	let unsubscribeLive: (() => void) | undefined;
	let shown: CandleInterval = defaultChartInterval;
	// The ranges subscribed to. An open chart keeps the candles that close
	// beyond its range, so a range is renewed only when a chart is requested.
	const ranges = { coin: limitStep, comparison: limitStep };
	// Covers every candle on the chart, including those that closed since the
	// chart asked for its range.
	const chartRange = () =>
		Math.max(
			intervals.get(shown)?.limit ?? limitStep,
			closedCandleCount(live.getSnapshot(shown), shown),
		);
	const requestCharts = () => {
		ranges.coin = ranges.comparison = chartRange();
		connection?.setSubscriptions(subscriptions());
	};
	const subscriptions = () => [
		{
			symbol: upper,
			interval: shown,
			limit: ranges.coin,
			indicators:
				catalogs?.[shown].items.map(({ parameters, type }) => ({
					parameters,
					type,
				})) ?? [],
		},
		...(comparing
			? [
					{
						symbol: comparisonSymbol,
						interval: shown,
						limit: ranges.comparison,
					},
				]
			: []),
	];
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
						state.chart ?? {
							history: {
								candles: [],
								panes: catalogs?.[interval].panes ?? [],
								shapes: [],
							},
						},
						interval,
						current.snapshot?.series,
					);
		const changed = current.input !== state;
		current.input = state;
		const candleCount = state.chart
			? state.chart.history.candles.length + state.chart.end.candles.length
			: 0;
		const hasOlder = Boolean(state.chart?.history.has_more);
		// Only a new state answers the request for older candles: an error left
		// from an earlier request does not.
		if (
			changed &&
			current.loadingMore &&
			(state.error ||
				(state.chart && (!hasOlder || candleCount >= current.limit)))
		)
			current.loadingMore = false;
		current.snapshot = {
			candleCount,
			currentPrice: state.chart?.end.candles.at(-1)?.close,
			series,
			connection: state.connection,
			freshness: state.freshness,
			error: state.error,
			isLoading: !state.chart && !state.error,
			isLoadingMore: current.loadingMore,
			hasMore: hasOlder,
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
			return selectComparisonLine(slots, chart);
		},
		subscribe,
		setEnabled(enabled) {
			if (comparing === enabled) return;
			comparing = enabled;
			ranges.comparison = chartRange();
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
			return intervals.get(shown)?.snapshot?.currentPrice;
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
				onConnectionChange(next) {
					// Candles may have closed since the last connection.
					if (next === "connecting") requestCharts();
					setConnection(next);
				},
				onMessage(message) {
					live.message(message);
					compared?.message(message);
				},
			});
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
			requestCharts();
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
			// Candles that closed while the chart was open are on it beyond the
			// range asked for, so the next range counts from the chart.
			const limit = current.snapshot.candleCount + limitStep;
			current.loadingMore = true;
			if (limit === current.limit) {
				// The request for this range failed; ask for it again.
				for (const subscription of subscriptions()) {
					connection.resync(subscription.symbol, selected);
				}
			} else {
				current.limit = limit;
				// Subscribing with a larger range makes the backend recalculate the
				// indicators over the whole extended range and send a new snapshot.
				requestCharts();
			}
			recompute(selected, true);
		},
	};
}

// How many candles have closed by now from the oldest one on the chart on.
function closedCandleCount(
	{ chart }: LiveCandlesState,
	interval: CandleInterval,
): number {
	const last = chart?.end.candles.at(-1);
	if (!chart || !last) return 0;
	const count = chart.history.candles.length + chart.end.candles.length;
	const { unit } = candleIntervals[interval];
	const closedSince = utcUnitsBetween(last.open_time, Date.now(), unit);
	return count - 1 + Math.max(0, closedSince);
}

const emptySnapshot: PriceHistorySnapshot = {
	candleCount: 0,
	series: createChartSeriesData(
		{ history: { candles: [], panes: [], shapes: [] } },
		CandleInterval["1h"],
	),
	connection: "connecting",
	freshness: "waiting",
	isLoading: true,
	isLoadingMore: false,
	hasMore: false,
};
