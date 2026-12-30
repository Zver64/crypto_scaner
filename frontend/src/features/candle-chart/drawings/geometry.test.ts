import { describe, expect, it } from "vitest";

import {
	clipPolygon,
	distanceToLine,
	insidePolygon,
	panelPosition,
	rayLine,
	visibleBox,
} from "@/features/candle-chart/drawings/geometry";

const pane = { height: 100, width: 200 };

describe("distanceToLine", () => {
	const line = { from: { x: 0, y: 0 }, to: { x: 10, y: 0 } };

	it("measures across the line and from its ends", () => {
		expect(distanceToLine({ x: 5, y: 3 }, line)).toBe(3);
		expect(distanceToLine({ x: 13, y: 4 }, line)).toBe(5);
	});

	it("measures to a line without length", () => {
		const point = { from: { x: 1, y: 1 }, to: { x: 1, y: 1 } };
		expect(distanceToLine({ x: 4, y: 5 }, point)).toBe(5);
	});
});

describe("rayLine", () => {
	it("goes on to the edge of the pane it meets first", () => {
		expect(rayLine({ x: 10, y: 50 }, { x: 20, y: 60 }, pane).to).toEqual({
			x: 60,
			y: 100,
		});
		expect(rayLine({ x: 10, y: 50 }, { x: 5, y: 50 }, pane).to).toEqual({
			x: 0,
			y: 50,
		});
	});

	it("reaches the second point outside the pane", () => {
		const through = { x: 400, y: 50 };
		expect(rayLine({ x: 300, y: 50 }, through, pane).to).toEqual(through);
	});

	it("stays a point without a direction", () => {
		const point = { x: 10, y: 10 };
		expect(rayLine(point, point, pane)).toEqual({ from: point, to: point });
	});
});

it("tells the inside of a triangle from its outside", () => {
	const triangle = [
		{ x: 0, y: 0 },
		{ x: 10, y: 0 },
		{ x: 0, y: 10 },
	];
	expect(insidePolygon({ x: 2, y: 2 }, triangle)).toBe(true);
	expect(insidePolygon({ x: 8, y: 8 }, triangle)).toBe(false);
});

it("cuts an area at the edges of the pane", () => {
	const wedge = [
		{ x: 100, y: 20 },
		{ x: 1e12 + 100, y: 20 },
		{ x: 100, y: 60 },
	];
	const cut = clipPolygon(wedge, pane);
	expect(cut).toHaveLength(4);
	for (const [index, corner] of [
		{ x: 100, y: 20 },
		{ x: 200, y: 20 },
		{ x: 200, y: 60 },
		{ x: 100, y: 60 },
	].entries()) {
		expect(cut[index]?.x).toBeCloseTo(corner.x);
		expect(cut[index]?.y).toBeCloseTo(corner.y);
	}
	const outside = wedge.map(({ x, y }) => ({ x, y: y + 100 }));
	expect(clipPolygon(outside, pane)).toEqual([]);
});

describe("visibleBox", () => {
	const line = (fromX: number, fromY: number, toX: number, toY: number) => ({
		from: { x: fromX, y: fromY },
		to: { x: toX, y: toY },
	});

	it("holds only the visible parts of the lines", () => {
		expect(visibleBox([line(-50, 0, 50, 100)], null, pane)).toEqual({
			height: 50,
			left: 0,
			top: 50,
			width: 50,
		});
		expect(visibleBox([line(20, 10, 60, 30)], null, pane)).toEqual({
			height: 20,
			left: 20,
			top: 10,
			width: 40,
		});
	});

	it("is absent for a line that passes the corner of the pane", () => {
		expect(visibleBox([line(-60, 50, 50, -60)], null, pane)).toBeNull();
		expect(visibleBox([line(10, -5, 90, -5)], null, pane)).toBeNull();
	});

	it("is the whole pane inside a filled area", () => {
		const outline = [
			{ x: -1000, y: -500 },
			{ x: 1500, y: -500 },
			{ x: 100, y: 2000 },
		];
		const lines = [
			line(-1000, -500, 1500, -500),
			line(1500, -500, 100, 2000),
			line(100, 2000, -1000, -500),
		];
		expect(visibleBox(lines, outline, pane)).toEqual({
			...pane,
			left: 0,
			top: 0,
		});
		expect(visibleBox(lines, null, pane)).toBeNull();
	});
});

describe("panelPosition", () => {
	const chart = { ...pane, left: 0, top: 0 };
	const panel = { height: 20, width: 80 };
	const place = (left: number, top: number, height = 0) =>
		panelPosition({ height, left, top, width: 0 }, chart, panel, 5);

	it("goes above the drawing, or under it without room above", () => {
		expect(place(100, 50)).toEqual({ left: 60, top: 25 });
		expect(place(100, 10)).toEqual({ left: 60, top: 15 });
	});

	it("stays inside the chart", () => {
		expect(place(0, 50).left).toBe(0);
		expect(place(200, 50).left).toBe(120);
		expect(place(100, 0, 100).top).toBe(0);
	});
});
