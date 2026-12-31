import type { UTCTimestamp } from "lightweight-charts";
import { describe, expect, it } from "vitest";

import {
	changedOptions,
	itemIndex,
	itemsInRange,
	itemUpdates,
	legendPositions,
	seriesItems,
} from "@/components/lightweight-chart/utils";

const point = (time: number, value: number) => ({
	time: time as UTCTimestamp,
	value,
});

describe("itemUpdates", () => {
	const history = [point(1, 10), point(2, 20)];
	const applied = { end: [point(3, 30), point(4, 40)], history };

	it("updates only the changed and appended items of the end", () => {
		expect(
			itemUpdates(applied, {
				end: [point(3, 30), point(4, 41), point(5, 50), point(6, 60)],
				history,
			}),
		).toEqual([
			{ historical: false, item: point(4, 41) },
			{ historical: false, item: point(5, 50) },
			{ historical: false, item: point(6, 60) },
		]);
		expect(itemUpdates(applied, { ...applied, end: [...applied.end] })).toEqual(
			[],
		);
	});

	it("updates an item before the last one in place", () => {
		expect(
			itemUpdates(applied, { end: [point(3, 31), point(4, 40)], history }),
		).toEqual([{ historical: true, item: point(3, 31) }]);
	});

	it("sets the data when the end loses or moves items", () => {
		expect(itemUpdates(applied, { end: [point(3, 30)], history })).toBeNull();
		expect(
			itemUpdates(applied, { end: [point(3, 30), point(5, 40)], history }),
		).toBeNull();
	});

	it("compares a new history by value, whatever its parts", () => {
		const all = [...applied.history, ...applied.end].map((item) => ({
			...item,
		}));
		expect(itemUpdates(applied, seriesItems(all))).toEqual([]);
		expect(
			itemUpdates(
				applied,
				seriesItems([...all.slice(0, -1), point(4, 41), point(5, 50)]),
			),
		).toEqual([
			{ historical: false, item: point(4, 41) },
			{ historical: false, item: point(5, 50) },
		]);
	});

	it("sets a history changed before the last item, prepended, or first set", () => {
		const all = [...applied.history, ...applied.end];
		expect(
			itemUpdates(applied, seriesItems([point(1, 11), ...all.slice(1)])),
		).toBeNull();
		expect(itemUpdates(applied, seriesItems([point(0, 0), ...all]))).toBeNull();
		expect(itemUpdates(seriesItems([]), seriesItems(all))).toBeNull();
		expect(itemUpdates(seriesItems([]), seriesItems([]))).toEqual([]);
	});
});

describe("item search", () => {
	const items = {
		end: [point(50, 5), point(60, 6)],
		history: [point(10, 1), point(20, 2), point(30, 3), point(40, 4)],
	};

	it("finds an item by its time in either part", () => {
		expect([10, 40, 50, 60].map((time) => itemIndex(items, time))).toEqual([
			0, 3, 4, 5,
		]);
		expect([5, 45, 70].map((time) => itemIndex(items, time))).toEqual([
			-1, -1, -1,
		]);
	});

	it("takes the items in a range with one more on each side", () => {
		const times = (from: number, to: number) =>
			itemsInRange(items, ({ time }) => time, { from, to }).map(
				({ time }) => time,
			);
		expect(times(25, 35)).toEqual([20, 30, 40]);
		expect(times(31, 39)).toEqual([30, 40]);
		expect(times(35, 45)).toEqual([30, 40, 50]);
		expect(times(55, 99)).toEqual([50, 60]);
		expect(times(-9, 99)).toEqual([10, 20, 30, 40, 50, 60]);
	});
});

it("applies only the options that changed", () => {
	const timeScale = { barSpacing: 7.5 };
	expect(
		changedOptions(
			{ handleScroll: true, timeScale },
			{ handleScroll: false, timeScale: { ...timeScale } },
		),
	).toEqual({ handleScroll: false });
});

describe("legend positions", () => {
	const positions = (groups: number[][]) =>
		legendPositions(groups, 100, 10, { entry: 5, group: 20, groupRow: 3 }).map(
			({ x, y }) => [x, y],
		);

	it("moves a group that does not fit the rest of a row to a new one", () => {
		expect(positions([[20, 15], [40], [30, 30]])).toEqual([
			[0, 0],
			[25, 0],
			[60, 0],
			[0, 13],
			[35, 13],
		]);
	});

	it("wraps whole entries of a group wider than a row, and starts the next group below it", () => {
		expect(positions([[60, 30, 50], [10]])).toEqual([
			[0, 0],
			[65, 0],
			[0, 10],
			[0, 23],
		]);
		expect(positions([[120, 10]])).toEqual([
			[0, 0],
			[0, 10],
		]);
	});
});
