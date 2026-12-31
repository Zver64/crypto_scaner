import type {
	DrawingSettings,
	DrawingShape,
	DrawingViewport,
	PricedPoint,
} from "@/features/candle-chart/drawings/types";
import { formatNumber } from "@/utils/number-format";

const ratios = [0, 0.236, 0.382, 0.5, 0.618, 0.786, 1];

// The levels between the prices of two points: 1 at the first point and 0 at
// the second one, as in TradingView. Extended ones continue to the right edge of
// the pane, and the price axis shows their prices. The others end at the right
// point, with the prices next to the ratios.
export function fibRetracementShape(
	[start, end]: readonly PricedPoint[],
	{ formatPrice, pane }: Pick<DrawingViewport, "formatPrice" | "pane">,
	{ extended }: Pick<DrawingSettings, "extended">,
): DrawingShape {
	if (!start || !end) {
		return {
			area: null,
			axisPrices: [],
			dashedLines: [],
			labels: [],
			lines: [],
		};
	}
	const left = Math.min(start.x, end.x);
	const pointsRight = Math.max(start.x, end.x);
	const right = extended ? Math.max(pointsRight, pane.width) : pointsRight;
	const levels = ratios.map((ratio) => ({
		price: end.price + ratio * (start.price - end.price),
		ratio,
		y: end.y + ratio * (start.y - end.y),
	}));
	// Right of the pane, extended levels leave nothing at its edge.
	const atEdge = extended && left < pane.width ? levels : [];
	return {
		area: [
			{ x: left, y: start.y },
			{ x: right, y: start.y },
			{ x: right, y: end.y },
			{ x: left, y: end.y },
		],
		axisPrices: atEdge.map(({ price, y }) => ({ price, y })),
		dashedLines: [{ from: start, to: end }],
		labels: extended
			? atEdge.map(({ ratio, y }) => ({
					point: { x: pane.width, y },
					side: "above-left",
					text: formatNumber(ratio),
				}))
			: levels.map(({ price, ratio, y }) => ({
					point: { x: right, y },
					side: "above-left",
					text: `${formatNumber(ratio)} (${formatPrice(price)})`,
				})),
		lines: levels.map(({ y }) => ({
			from: { x: left, y },
			to: { x: right, y },
		})),
	};
}
