import { describe, expect, it } from "vitest";

import type { TableRow } from "@/api/generated/models";
import {
	filterMarketScanRows,
	marketCapUnavailableReason,
} from "@/features/market-scan/results-table/utils";

const items: TableRow[] = [
	{ symbol: "ZZZUSDT", markets: ["spot"], cells: {} },
	{ symbol: "AdaUsdt", markets: ["spot"], cells: {} },
	{ symbol: "AAAUSDT", markets: ["spot"], cells: {} },
];

it("explains a missing market cap", () => {
	expect(marketCapUnavailableReason("market_cap_missing")).toBe(
		"Market capitalization data is unavailable for this instrument.",
	);
});

describe("filterMarketScanRows", () => {
	it("returns the complete backend-ordered result for an empty filter", () => {
		expect(filterMarketScanRows(items, "  ")).toEqual(items);
	});

	it("matches partial symbols without case sensitivity", () => {
		expect(filterMarketScanRows(items, "usdt")).toEqual(items);
		expect(filterMarketScanRows(items, "ada")).toEqual([items[1]]);
	});

	it("returns no rows for a missing symbol", () => {
		expect(filterMarketScanRows(items, "BTC")).toEqual([]);
	});

	it("preserves exact symbols, values, object identity, and backend order", () => {
		const filtered = filterMarketScanRows(items, "a");

		expect(filtered).toEqual([items[1], items[2]]);
		expect(filtered[0]).toBe(items[1]);
		expect(items.map((row) => row.symbol)).toEqual([
			"ZZZUSDT",
			"AdaUsdt",
			"AAAUSDT",
		]);
	});
});
