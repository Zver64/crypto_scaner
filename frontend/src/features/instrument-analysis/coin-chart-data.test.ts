import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type {
	Candle,
	ChartIndicatorCatalog,
	ChartPageResponse,
	LiveCandleClientMessage,
} from "@/api/generated/models";
import { createCoinChartData } from "@/features/instrument-analysis/coin-chart-data";

const rsiPanes = [{ key: "rsi", scale: { levels: [], max: 100, min: 0 } }];
const rsiCatalog: ChartIndicatorCatalog = {
	items: [{ id: "rsi-14", parameters: { period: 14 }, type: "rsi" }],
	panes: rsiPanes,
};

const rsiCatalogs = {
	"1h": rsiCatalog,
	"1d": rsiCatalog,
	"1w": rsiCatalog,
	"1M": rsiCatalog,
};

const rsiValues = (source: ReturnType<typeof createCoinChartData>) =>
	source
		.getSnapshot("1h")
		.series.shapes.flatMap((shape) =>
			shape.kind === "line"
				? [...shape.data.history, ...shape.data.end].flatMap((slot) =>
						"value" in slot ? [slot.value] : [],
					)
				: [],
		);

vi.mock("@/api/session", () => ({
	getSessionToken: async () => "session-token",
	invalidateSessionToken: () => {},
}));

const checkSession = async () => undefined;

class FakeSocket {
	static OPEN = 1;
	static current: FakeSocket | undefined;
	readyState = FakeSocket.OPEN;
	sent: LiveCandleClientMessage[] = [];
	private onMessage?: (event: { data: string }) => void;
	private onOpen?: () => void;
	private onClose?: () => void;
	constructor() {
		FakeSocket.current = this;
	}
	addEventListener(type: string, callback: (event: { data: string }) => void) {
		if (type === "message") this.onMessage = callback;
		if (type === "open") this.onOpen = () => callback({ data: "" });
		if (type === "close") this.onClose = () => callback({ data: "" });
	}
	send(data: string) {
		this.sent.push(JSON.parse(data));
	}
	emitOpen() {
		this.onOpen?.();
	}
	emitClose() {
		this.onClose?.();
	}
	emitMessage(message: unknown) {
		this.onMessage?.({ data: JSON.stringify(message) });
	}
	close() {
		this.readyState = 3;
	}
}

// The candle opened at hour 2 is the forming one.
beforeEach(() => {
	vi.useFakeTimers({ now: Date.UTC(2026, 7, 27, 2, 30) });
});

afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
	FakeSocket.current = undefined;
});

function candle(hour: number, close = 12): Candle {
	const open = new Date(Date.UTC(2026, 7, 27, hour));
	return {
		open_time: open.toISOString().replace(".000Z", "Z"),
		close_time: new Date(open.getTime() + 3_599_999).toISOString(),
		open: 10,
		high: 100,
		low: 9,
		close,
		volume: 10,
		quote_asset_volume: 20,
		trade_count: 4,
	};
}

function chart(
	candles: Candle[],
	values: number[],
	hasMore: boolean,
): ChartPageResponse {
	return {
		symbol: "BTCUSDT",
		interval: "1h",
		candles,
		has_more: hasMore,
		next_before: hasMore ? (candles[0]?.open_time ?? null) : null,
		shapes: [
			{
				kind: "line",
				id: "rsi",
				indicator: "0",
				placement: "pane",
				pane: "rsi",
				title: "RSI 14",
				color: "blue.5",
				points: values.map((value, index) => ({
					time: candles[candles.length - values.length + index]
						?.open_time as string,
					value,
				})),
			},
		],
		panes: rsiPanes,
	};
}

it("renders backend snapshots, merges current-candle tails, and extends the range over WebSocket", async () => {
	vi.stubGlobal("window", {
		location: { href: "https://example.com/coin" },
		Telegram: { WebApp: { initData: "signed-data" } },
	});
	vi.stubGlobal("WebSocket", FakeSocket);
	const fetch = vi.fn<typeof globalThis.fetch>();
	vi.stubGlobal("fetch", fetch);
	const source = createCoinChartData("btcusdt", checkSession);
	source.setCatalogs(rsiCatalogs);
	try {
		source.show("1h");
		source.start();
		await vi.waitFor(() => expect(FakeSocket.current).toBeDefined());
		const socket = FakeSocket.current;
		if (!socket) throw new Error("Missing socket");
		socket.emitOpen();
		expect(
			socket.sent.map(({ type, interval, limit }) => [type, interval, limit]),
		).toEqual([["subscribe", "1h", 200]]);
		expect(source.getSnapshot("1h").isLoading).toBe(true);
		// The panes of the catalog size the chart before its first snapshot.
		expect(source.getSnapshot("1h").series.panes.map(({ key }) => key)).toEqual(
			["rsi"],
		);

		const base = { type: "snapshot", symbol: "BTCUSDT", interval: "1h" };
		socket.emitMessage({
			...base,
			version: 1,
			chart: chart([candle(1), candle(2, 14)], [60, 70], true),
		});
		const daily = source.getSnapshot("1d");
		expect(rsiValues(source)).toEqual([60, 70]);

		// A trade replaces only the current candle and its RSI point.
		socket.emitMessage({
			...base,
			type: "update",
			version: 2,
			chart: chart([candle(2, 15)], [72], true),
		});
		expect(source.getSnapshot("1h")).toMatchObject({
			candleCount: 2,
			currentPrice: 15,
		});
		expect(rsiValues(source)).toEqual([60, 72]);
		// An update without its preceding version is never applied.
		socket.emitMessage({
			...base,
			type: "update",
			version: 4,
			chart: chart([candle(2, 99)], [99], true),
		});
		expect(rsiValues(source).at(-1)).toBe(72);

		source.loadOlder("1h");
		expect(socket.sent.at(-1)).toMatchObject({
			type: "subscribe",
			interval: "1h",
			limit: 202,
		});
		expect(source.getSnapshot("1h").isLoadingMore).toBe(true);
		// The extended range replaces every RSI point with a full recalculation.
		socket.emitMessage({
			...base,
			version: 3,
			chart: chart([candle(0), candle(1), candle(2, 15)], [50, 61, 73], false),
		});
		expect(source.getSnapshot("1h").isLoadingMore).toBe(false);
		expect(rsiValues(source)).toEqual([50, 61, 73]);
		expect(source.getSnapshot("1d")).toBe(daily);
		expect(fetch).not.toHaveBeenCalled();
	} finally {
		source.stop();
	}
});

it("counts each older range from the candles on the chart, without a limit, and repeats a failed one", async () => {
	vi.stubGlobal("window", {
		location: { href: "https://example.com/coin" },
		Telegram: { WebApp: { initData: "signed-data" } },
	});
	vi.stubGlobal("WebSocket", FakeSocket);
	const source = createCoinChartData("btcusdt", checkSession);
	try {
		source.show("1h");
		source.start();
		await vi.waitFor(() => expect(FakeSocket.current).toBeDefined());
		const socket = FakeSocket.current;
		if (!socket) throw new Error("Missing socket");
		socket.emitOpen();
		const base = { symbol: "BTCUSDT", interval: "1h" };
		const emitSnapshot = (version: number, count: number, hasMore: boolean) =>
			socket.emitMessage({
				...base,
				type: "snapshot",
				version,
				chart: chart(
					Array.from({ length: count }, (_, index) => candle(index - count)),
					[],
					hasMore,
				),
			});
		const limits = () => socket.sent.map(({ limit }) => limit);

		// Many candles closed since the chart asked for its first range.
		emitSnapshot(1, 2_300, true);
		source.loadOlder("1h");
		expect(limits()).toEqual([200, 2_500]);

		const fail = () =>
			socket.emitMessage({ ...base, type: "error", message: "Unavailable" });
		fail();
		expect(source.getSnapshot("1h").isLoadingMore).toBe(false);
		// The error stays until the next answer, but one request at a time waits.
		source.loadOlder("1h");
		source.loadOlder("1h");
		expect(limits()).toEqual([200, 2_500, 2_500]);
		expect(source.getSnapshot("1h").isLoadingMore).toBe(true);

		emitSnapshot(2, 2_500, true);
		expect(source.getSnapshot("1h")).toMatchObject({
			candleCount: 2_500,
			hasMore: true,
			isLoadingMore: false,
		});
		source.loadOlder("1h");
		emitSnapshot(3, 2_600, false);
		expect(source.getSnapshot("1h")).toMatchObject({
			hasMore: false,
			isLoadingMore: false,
		});
		source.loadOlder("1h");
		expect(limits()).toEqual([200, 2_500, 2_500, 2_700]);
	} finally {
		source.stop();
	}
});

it("streams only the interval on screen and keeps the last chart of others as stale", async () => {
	vi.stubGlobal("window", {
		location: { href: "https://example.com/coin" },
		Telegram: { WebApp: { initData: "signed-data" } },
	});
	vi.stubGlobal("WebSocket", FakeSocket);
	const source = createCoinChartData("btcusdt", checkSession);
	source.setCatalogs(rsiCatalogs);
	try {
		source.show("1h");
		source.start();
		await vi.waitFor(() => expect(FakeSocket.current).toBeDefined());
		const socket = FakeSocket.current;
		if (!socket) throw new Error("Missing socket");
		socket.emitOpen();
		socket.emitMessage({
			type: "snapshot",
			symbol: "BTCUSDT",
			interval: "1h",
			version: 1,
			chart: chart([candle(1), candle(2)], [60, 70], true),
		});
		source.loadOlder("1d");
		source.show("1d");
		expect(
			socket.sent.map(({ type, interval, limit }) => [type, interval, limit]),
		).toEqual([
			["subscribe", "1h", 200],
			["unsubscribe", "1h", 200],
			["subscribe", "1d", 200],
		]);

		const { series } = source.getSnapshot("1h");
		socket.emitMessage({
			type: "unsubscribed",
			symbol: "BTCUSDT",
			interval: "1h",
		});
		const hourly = source.getSnapshot("1h");
		expect(hourly.candleCount).toBe(2);
		expect(hourly.freshness).toBe("stale");
		// A freshness change keeps the chart-ready data, so nothing is redrawn.
		expect(hourly.series).toBe(series);
	} finally {
		source.stop();
	}
});

it("streams Bitcoin for comparison only while enabled, with the interval and range of the coin", async () => {
	vi.stubGlobal("window", {
		location: { href: "https://example.com/coin" },
		Telegram: { WebApp: { initData: "signed-data" } },
	});
	vi.stubGlobal("WebSocket", FakeSocket);
	expect(
		createCoinChartData("btcusdt", checkSession).comparison,
	).toBeUndefined();
	const source = createCoinChartData("ethusdt", checkSession);
	source.setCatalogs(rsiCatalogs);
	const comparison = source.comparison;
	if (!comparison) throw new Error("Missing comparison");
	const lineValues = () => {
		const { end, history } = comparison.getLine("1h").data;
		return [...history, ...end].map((slot) =>
			"value" in slot ? slot.value : null,
		);
	};
	try {
		source.show("1h");
		source.start();
		await vi.waitFor(() => expect(FakeSocket.current).toBeDefined());
		const socket = FakeSocket.current;
		if (!socket) throw new Error("Missing socket");
		socket.emitOpen();
		const sent = () =>
			socket.sent.map(({ type, symbol, interval, limit }) => [
				type,
				symbol,
				interval,
				limit,
			]);
		expect(sent()).toEqual([["subscribe", "ETHUSDT", "1h", 200]]);

		comparison.setEnabled(true);
		expect(sent().at(-1)).toEqual(["subscribe", "BTCUSDT", "1h", 200]);
		expect(socket.sent.at(-1)?.indicators).toBeUndefined();

		const base = { type: "snapshot", interval: "1h", version: 1 };
		socket.emitMessage({
			...base,
			symbol: "ETHUSDT",
			chart: {
				...chart([candle(1), candle(3)], [60, 70], true),
				symbol: "ETHUSDT",
			},
		});
		expect(lineValues()).toEqual([]);
		// Bitcoin candles outside the coin's slots are dropped, and a slot
		// without a Bitcoin candle stays empty.
		socket.emitMessage({
			...base,
			symbol: "BTCUSDT",
			chart: {
				...chart([candle(0, 20), candle(1, 21), candle(3, 23)], [], true),
				shapes: [],
				panes: [],
			},
		});
		expect(lineValues()).toEqual([21, null, 23]);
		expect(source.getSnapshot("1h").candleCount).toBe(2);
		expect(comparison.getLine("1h")).toBe(comparison.getLine("1h"));

		source.loadOlder("1h");
		expect(sent().slice(-2)).toEqual([
			["subscribe", "ETHUSDT", "1h", 202],
			["subscribe", "BTCUSDT", "1h", 202],
		]);
		source.show("1d");
		expect(sent().slice(-4)).toEqual([
			["unsubscribe", "ETHUSDT", "1h", 202],
			["unsubscribe", "BTCUSDT", "1h", 202],
			["subscribe", "ETHUSDT", "1d", 200],
			["subscribe", "BTCUSDT", "1d", 200],
		]);

		comparison.setEnabled(false);
		expect(sent().at(-1)).toEqual(["unsubscribe", "BTCUSDT", "1d", 200]);
		expect(lineValues()).toEqual([]);
	} finally {
		source.stop();
	}
});

// An open hourly chart of 299 closed candles and the forming one, which asked
// for 200: the others closed since.
async function openLongChart() {
	vi.stubGlobal("window", {
		location: { href: "https://example.com/coin" },
		Telegram: { WebApp: { initData: "signed-data" } },
	});
	vi.stubGlobal("WebSocket", FakeSocket);
	const source = createCoinChartData("ethusdt", checkSession);
	source.show("1h");
	source.start();
	await vi.waitFor(() => expect(FakeSocket.current).toBeDefined());
	const socket = FakeSocket.current;
	if (!socket) throw new Error("Missing socket");
	socket.emitOpen();
	socket.emitMessage({
		type: "snapshot",
		symbol: "ETHUSDT",
		interval: "1h",
		version: 1,
		chart: {
			...chart(
				Array.from({ length: 300 }, (_, index) => candle(index - 297)),
				[],
				true,
			),
			symbol: "ETHUSDT",
		},
	});
	return { socket, source };
}

const sentRanges = ({ sent }: FakeSocket) =>
	sent.map(({ limit, symbol, type }) => [type, symbol, limit]);

it("asks for the comparison over the whole chart when it is enabled after candles closed", async () => {
	const { socket, source } = await openLongChart();
	try {
		// Only Bitcoin is requested: the coin already has its whole chart.
		source.comparison?.setEnabled(true);
		source.comparison?.setEnabled(false);
		expect(sentRanges(socket)).toEqual([
			["subscribe", "ETHUSDT", 200],
			["subscribe", "BTCUSDT", 299],
			["unsubscribe", "BTCUSDT", 299],
		]);
	} finally {
		source.stop();
	}
});

it("repeats a failed older range for the comparison too", async () => {
	const { socket, source } = await openLongChart();
	try {
		source.comparison?.setEnabled(true);
		source.loadOlder("1h");
		const older = [
			["subscribe", "ETHUSDT", 500],
			["subscribe", "BTCUSDT", 500],
		];
		expect(sentRanges(socket).slice(-2)).toEqual(older);
		socket.emitMessage({
			type: "error",
			symbol: "ETHUSDT",
			interval: "1h",
			message: "Unavailable",
		});
		socket.sent = [];
		source.loadOlder("1h");
		expect(sentRanges(socket)).toEqual(older);
	} finally {
		source.stop();
	}
});

it("keeps every candle of the chart in the range after a reconnect", async () => {
	const { socket, source } = await openLongChart();
	try {
		// Three candles close while the connection is down.
		vi.setSystemTime(Date.UTC(2026, 7, 27, 5, 30));
		socket.emitClose();
		await vi.advanceTimersByTimeAsync(1_000);
		const reconnected = FakeSocket.current;
		if (!reconnected || reconnected === socket)
			throw new Error("Missing socket");
		reconnected.emitOpen();
		expect(sentRanges(reconnected)).toEqual([["subscribe", "ETHUSDT", 302]]);
	} finally {
		source.stop();
	}
});

it("streams the current price for the page without a chart or catalogs, and adds the indicators once the catalogs arrive", async () => {
	vi.stubGlobal("window", {
		location: { href: "https://example.com/coin" },
		Telegram: { WebApp: { initData: "signed-data" } },
	});
	vi.stubGlobal("WebSocket", FakeSocket);
	// The page starts the source although the chart, which selects the
	// interval, is not shown and the catalogs have not loaded.
	const source = createCoinChartData("ethusdt", checkSession);
	try {
		source.start();
		await vi.waitFor(() => expect(FakeSocket.current).toBeDefined());
		const socket = FakeSocket.current;
		if (!socket) throw new Error("Missing socket");
		socket.emitOpen();
		expect(socket.sent).toEqual([
			{
				type: "subscribe",
				symbol: "ETHUSDT",
				interval: "1d",
				limit: 200,
				indicators: [],
			},
		]);
		expect(source.getCurrentPrice()).toBeUndefined();
		socket.emitMessage({
			type: "snapshot",
			symbol: "ETHUSDT",
			interval: "1d",
			version: 1,
			chart: {
				...chart([candle(1), candle(2, 17)], [], true),
				symbol: "ETHUSDT",
				interval: "1d",
				shapes: [],
				panes: [],
			},
		});
		expect(source.getCurrentPrice()).toBe(17);

		source.setCatalogs(rsiCatalogs);
		expect(socket.sent.at(-1)).toEqual({
			type: "subscribe",
			symbol: "ETHUSDT",
			interval: "1d",
			limit: 200,
			indicators: [{ parameters: { period: 14 }, type: "rsi" }],
		});
		// The price stays until the snapshot with the indicators arrives.
		expect(source.getCurrentPrice()).toBe(17);
	} finally {
		source.stop();
	}
});
