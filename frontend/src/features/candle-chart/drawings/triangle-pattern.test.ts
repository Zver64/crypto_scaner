import { describe, expect, it } from "vitest";

import { trianglePatternShape } from "@/features/candle-chart/drawings/triangle-pattern";
import type { ScreenPoint } from "@/features/candle-chart/drawings/types";

type Place = [x: number, y: number];
const at = ([x, y]: Place): ScreenPoint => ({ x, y });
const shape = (places: Place[]) => trianglePatternShape(places.map(at));

describe("the triangle of a pattern", () => {
	it.each<[string, Place[], Place, Place]>([
		[
			"joins A, the meeting point of the lines and the vertical through A",
			[
				[0, 0],
				[10, 100],
				[20, 20],
				[30, 100],
			],
			[100, 100],
			[0, 100],
		],
		[
			"follows a sloping line B-D to the vertical through A",
			[
				[0, 0],
				[10, 90],
				[20, 20],
				[30, 70],
			],
			[50, 50],
			[0, 100],
		],
		[
			"starts from a trough as well",
			[
				[0, 100],
				[10, 10],
				[20, 80],
				[30, 30],
			],
			[50, 50],
			[0, 0],
		],
	])("%s", (_, places, expectedApex, expectedBase) => {
		const { area, dashedLines } = shape(places);
		const [a, apex, base] = area ?? [];
		expect(a).toEqual(places.map(at)[0]);
		expect(apex?.x).toBeCloseTo(expectedApex[0]);
		expect(apex?.y).toBeCloseTo(expectedApex[1]);
		expect(base?.x).toBeCloseTo(expectedBase[0]);
		expect(base?.y).toBeCloseTo(expectedBase[1]);
		expect(dashedLines).toEqual([
			{ from: a, to: apex },
			{ from: base, to: apex },
			{ from: a, to: base },
		]);
	});

	it.each<[string, Place, Place, Place, Place]>([
		["are parallel", [0, 0], [10, 50], [20, 0], [30, 50]],
		[
			"are parallel but for rounding",
			[0, 0.1],
			[0.3, 50.1],
			[0.1, 0.3],
			[0.4, 50.3],
		],
		["diverge from a point on the left", [0, 40], [10, 60], [20, 20], [30, 80]],
		["meet between the points", [0, 0], [10, 100], [20, 60], [30, 0]],
		[
			"meet at C, where D is as well",
			[0.1, 0.3],
			[10.7, 90.1],
			[20.3, 20.9],
			[20.3, 20.9],
		],
		["have A and C at the same time", [0, 0], [10, 100], [0, 20], [30, 60]],
		["have B and D at the same time", [0, 0], [30, 100], [20, 20], [30, 60]],
	])("is absent while the lines %s", (_, ...places) => {
		const [a, b, c, d] = places.map(at);
		expect(shape(places)).toMatchObject({
			area: null,
			dashedLines: [
				{ from: a, to: c },
				{ from: b, to: d },
			],
			lines: [
				{ from: a, to: b },
				{ from: b, to: c },
				{ from: c, to: d },
			],
		});
	});
});

it("labels peaks above and troughs below", () => {
	const sides = (places: Place[]) =>
		shape(places).labels.map(({ side }) => side);
	expect(
		sides([
			[0, 0],
			[10, 90],
			[20, 20],
			[30, 70],
		]),
	).toEqual(["above", "below", "above", "below"]);
	expect(
		sides([
			[0, 90],
			[10, 0],
		]),
	).toEqual(["below", "above"]);
});
