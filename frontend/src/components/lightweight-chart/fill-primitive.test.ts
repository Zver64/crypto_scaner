import type {
	Logical,
	SeriesAttachedParameter,
	Time,
	UTCTimestamp,
} from "lightweight-charts";
import { expect, it } from "vitest";

import { createFillPrimitive } from "@/components/lightweight-chart/fill-primitive";
import { seriesItems } from "@/components/lightweight-chart/utils";

const width = 365;
const barCount = 200;

// The horizontal extent of a fill over bars 0 to barCount, with the time scale
// geometry of Lightweight Charts.
function filledExtent(barSpacing: number, rightOffset: number) {
	const rightBorder = barCount - 1 + rightOffset;
	const coordinate = (index: number) =>
		width - (rightBorder - index + 0.5) * barSpacing - 1;
	const primitive = createFillPrimitive(
		seriesItems(
			Array.from({ length: barCount }, (_, index) => ({
				base: 0,
				color: "#00ff00",
				time: index as UTCTimestamp,
				value: 1,
			})),
		),
	);
	primitive.attached?.({
		chart: {
			timeScale: () => ({
				getVisibleLogicalRange: () => ({
					from: (rightBorder - width / barSpacing + 1) as Logical,
					to: rightBorder as Logical,
				}),
				timeToCoordinate: (time: number) => coordinate(time),
				timeToIndex: (time: number) => time,
			}),
		},
		requestUpdate: () => {},
		series: {
			options: () => ({ visible: true }),
			priceToCoordinate: (price: number) => price,
		},
	} as unknown as SeriesAttachedParameter<Time>);
	primitive.updateAllViews?.();
	const xs: number[] = [];
	const context = {
		beginPath: () => {},
		closePath: () => {},
		fill: () => {},
		lineTo: (x: number) => xs.push(x),
	};
	primitive
		.paneViews?.()[0]
		?.renderer()
		?.draw({
			useMediaCoordinateSpace: (draw: (scope: object) => void) =>
				draw({ context }),
		} as never);
	return { from: Math.min(...xs), points: xs.length / 2, to: Math.max(...xs) };
}

it.each([
	[7.5, -20.1],
	[7.5, -20.6],
	[2, -10.3],
	[40, -50.45],
])(
	"fills the canvas to both edges at bar spacing %d and offset %d",
	(barSpacing, rightOffset) => {
		const { from, points, to } = filledExtent(barSpacing, rightOffset);
		expect(from).toBeLessThanOrEqual(0);
		expect(to).toBeGreaterThanOrEqual(width);
		// Only the visible points are walked.
		expect(points).toBeLessThan(width / barSpacing + 6);
	},
);
