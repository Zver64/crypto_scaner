import { describe, expect, it } from "vitest";

import type { CandleInterval } from "@/api/generated/models";
import { seriesItems } from "@/components/lightweight-chart";
import {
	positionTime,
	shiftTime,
	timePosition,
} from "@/features/candle-chart/drawings/time-position";
import { toUtcTimestamp } from "@/features/candle-chart/utils";

function candles(interval: CandleInterval, ...times: string[]) {
	return {
		interval,
		slots: seriesItems(times.map((time) => ({ time: toUtcTimestamp(time) }))),
	};
}

const hourly = candles("1h", "2026-03-10T10:00:00Z", "2026-03-10T11:00:00Z");
const daily = candles("1d", "2026-03-10T00:00:00Z", "2026-03-11T00:00:00Z");
// Mondays.
const weekly = candles("1w", "2026-03-09T00:00:00Z", "2026-03-16T00:00:00Z");
const monthly = candles("1M", "2026-01-01T00:00:00Z", "2026-02-01T00:00:00Z");

describe("timePosition", () => {
	it.each([
		["inside a loaded candle", daily, "2026-03-11T15:30:00Z", 1],
		["hours before", hourly, "2026-03-10T07:59:00Z", -3],
		["hours after", hourly, "2026-03-10T13:10:00Z", 3],
		["days after", daily, "2026-03-13T23:00:00Z", 3],
		["weeks before, from Monday", weekly, "2026-03-08T23:00:00Z", -1],
		["weeks after, from Monday", weekly, "2026-03-29T12:00:00Z", 2],
		["months before", monthly, "2025-11-30T00:00:00Z", -2],
		["months after", monthly, "2026-04-30T23:00:00Z", 3],
	])("finds the candle %s", (_name, data, time, position) => {
		expect(timePosition(data, time)).toBe(position);
	});

	it("stands on the candle before a hole in the data", () => {
		const data = candles("1d", "2026-03-10T00:00:00Z", "2026-03-20T00:00:00Z");
		expect(timePosition(data, "2026-03-15T00:00:00Z")).toBe(0);
	});

	it("knows no place without candles", () => {
		expect(timePosition(candles("1d"), "2026-03-10T00:00:00Z")).toBeNull();
		expect(positionTime(candles("1d"), 0)).toBeNull();
	});
});

it.each([hourly, daily, weekly, monthly])(
	"returns to the same position from its time ($interval)",
	(data) => {
		for (const position of [-14, -1, 0, 1, 2, 14]) {
			const time = positionTime(data, position);
			expect(time && timePosition(data, time)).toBe(position);
		}
	},
);

describe("shiftTime", () => {
	it("keeps the place inside the candle", () => {
		expect(shiftTime("2026-03-10T05:30:00Z", 2, "1d")).toBe(
			"2026-03-12T05:30:00.000Z",
		);
	});

	it("stays in the month at its end", () => {
		expect(shiftTime("2026-01-31T00:00:00Z", 1, "1M")).toBe(
			"2026-02-28T00:00:00.000Z",
		);
	});

	it("stays within the years the API accepts", () => {
		expect(shiftTime("1971-01-01T00:00:00Z", -100, "1M")).toBe(
			"1970-01-01T00:00:00.000Z",
		);
	});
});
