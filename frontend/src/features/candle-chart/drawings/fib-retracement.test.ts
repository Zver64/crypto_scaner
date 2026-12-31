import { expect, it } from "vitest";

import { fibRetracementShape } from "@/features/candle-chart/drawings/fib-retracement";

const viewport = {
	formatPrice: (price: number) => price.toFixed(1),
	pane: { height: 1200, width: 500 },
};

// A move drawn from right to left. Its prices are more exact than its pixels.
const shapeAt = (startX: number, endX: number, extended = true) =>
	fibRetracementShape(
		[
			{ price: 1000.4, x: startX, y: 100 },
			{ price: 0.4, x: endX, y: 1100 },
		],
		viewport,
		{ extended },
	);

it("puts the levels between the second point and the first one", () => {
	const { axisPrices, labels, lines } = shapeAt(300, 100);
	const expected: [ratio: string, price: number, y: number][] = [
		["0", 0.4, 1100],
		["0.236", 236.4, 864],
		["0.382", 382.4, 718],
		["0.5", 500.4, 600],
		["0.618", 618.4, 482],
		["0.786", 786.4, 314],
		["1", 1000.4, 100],
	];
	expect(lines).toHaveLength(expected.length);
	for (const [index, [ratio, price, y]] of expected.entries()) {
		expect(lines[index]?.from.y).toBeCloseTo(y);
		expect(lines[index]?.to.y).toBeCloseTo(y);
		expect(axisPrices[index]?.price).toBeCloseTo(price);
		expect(axisPrices[index]?.y).toBeCloseTo(y);
		expect(labels[index]?.text).toBe(ratio);
		expect(labels[index]?.point.y).toBeCloseTo(y);
	}
});

it("runs from the left point to the edge of the pane or a point past it", () => {
	const ends = (startX: number, endX: number) => {
		const [line] = shapeAt(startX, endX).lines;
		return [line?.from.x, line?.to.x];
	};
	expect(ends(300, 100)).toEqual([100, 500]);
	expect(ends(-50, 700)).toEqual([-50, 700]);
});

it("shows no ratios and prices while it is right of the pane", () => {
	expect(shapeAt(700, 600)).toMatchObject({ axisPrices: [], labels: [] });
	expect(shapeAt(700, 400).axisPrices).toHaveLength(7);
});

it("ends at the right point with the prices there when it is not extended", () => {
	const { area, axisPrices, labels, lines } = shapeAt(300, 100, false);
	expect(axisPrices).toEqual([]);
	expect(Math.max(...(area ?? []).map(({ x }) => x))).toBe(300);
	expect(lines.map(({ from, to }) => [from.x, to.x])).toEqual(
		lines.map(() => [100, 300]),
	);
	expect(labels.map(({ point }) => point)).toEqual(lines.map(({ to }) => to));
	expect(labels.map(({ text }) => text)).toEqual([
		"0 (0.4)",
		"0.236 (236.4)",
		"0.382 (382.4)",
		"0.5 (500.4)",
		"0.618 (618.4)",
		"0.786 (786.4)",
		"1 (1000.4)",
	]);
});
