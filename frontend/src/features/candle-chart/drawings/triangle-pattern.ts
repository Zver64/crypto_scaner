import type {
	DrawingLabel,
	DrawingShape,
	ScreenPoint,
} from "@/features/candle-chart/drawings/types";

const labels = ["A", "B", "C", "D"];

// The sine of the angle between two lines below which they count as parallel:
// a smaller one is only a rounding error.
const parallelSine = 1e-9;

// How many pixels right of the points the lines must meet. Lines that meet in
// a point, as when D is on C, would otherwise do so right of it by rounding.
const minApexDistance = 0.5;

// The swings A-B-C-D and the triangle they converge in. While its lines do not
// converge right of the points, only the lines A-C and B-D are dashed.
export function trianglePatternShape(
	points: readonly ScreenPoint[],
): DrawingShape {
	const [a, b, c, d] = points;
	const swings = {
		axisPrices: [],
		labels: swingLabels(points),
		lines: points.flatMap((from, index) => {
			const to = points[index + 1];
			return to ? [{ from, to }] : [];
		}),
	};
	if (!a || !b || !c || !d) return { ...swings, area: null, dashedLines: [] };
	const triangle = convergingTriangle(a, b, c, d);
	if (triangle === null) {
		return {
			...swings,
			area: null,
			dashedLines: [
				{ from: a, to: c },
				{ from: b, to: d },
			],
		};
	}
	const { apex, base } = triangle;
	return {
		...swings,
		area: [a, apex, base],
		dashedLines: [
			{ from: a, to: apex },
			{ from: base, to: apex },
			{ from: a, to: base },
		],
	};
}

// Peaks are labeled above and troughs below.
function swingLabels(points: readonly ScreenPoint[]): DrawingLabel[] {
	const [a, b] = points;
	if (!a || !b) return [];
	const startsWithPeak = a.y < b.y;
	return points.flatMap((point, index) => {
		const text = labels[index];
		const peak = (index % 2 === 0) === startsWithPeak;
		return text ? [{ point, side: peak ? "above" : "below", text }] : [];
	});
}

// The apex where the lines A-C and B-D meet, and the point of B-D on the
// vertical through A. Null unless the apex is right of all the points.
function convergingTriangle(
	a: ScreenPoint,
	b: ScreenPoint,
	c: ScreenPoint,
	d: ScreenPoint,
): { apex: ScreenPoint; base: ScreenPoint } | null {
	const ac = { x: c.x - a.x, y: c.y - a.y };
	const bd = { x: d.x - b.x, y: d.y - b.y };
	const cross = ac.x * bd.y - ac.y * bd.x;
	const lengths = Math.hypot(ac.x, ac.y) * Math.hypot(bd.x, bd.y);
	if (bd.x === 0 || Math.abs(cross) <= parallelSine * lengths) return null;
	const share = ((b.x - a.x) * bd.y - (b.y - a.y) * bd.x) / cross;
	const apex = { x: a.x + share * ac.x, y: a.y + share * ac.y };
	if (apex.x < Math.max(a.x, b.x, c.x, d.x) + minApexDistance) return null;
	return {
		apex,
		base: { x: a.x, y: b.y + ((a.x - b.x) / bd.x) * bd.y },
	};
}
