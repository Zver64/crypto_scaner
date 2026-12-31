import {
	IconArrowUpRight,
	IconLine,
	IconMinus,
	type Icon,
} from "@tabler/icons-react";

import type { ChartDrawingKind } from "@/api/generated/models";
import { fibRetracementShape } from "@/features/candle-chart/drawings/fib-retracement";
import { FibRetracementIcon } from "@/features/candle-chart/drawings/fib-retracement-icon";
import { rayLine } from "@/features/candle-chart/drawings/geometry";
import { trianglePatternShape } from "@/features/candle-chart/drawings/triangle-pattern";
import { TrianglePatternIcon } from "@/features/candle-chart/drawings/triangle-pattern-icon";
import type {
	DrawingSettings,
	DrawingShape,
	DrawingViewport,
	PricedPoint,
	ScreenLine,
} from "@/features/candle-chart/drawings/types";

type DrawingGroup = "lines" | "figures";

// The groups of the kinds, in the order of the toolbar.
export const drawingGroupIcons: Record<DrawingGroup, Icon> = {
	lines: IconLine,
	figures: FibRetracementIcon,
};

interface DrawingKindDefinition {
	group: DrawingGroup;
	icon: Icon;
	label: string;
	pointCount: number;
	// The point is only a price: it is drawn in the middle of the pane, and its
	// time never changes.
	priceOnly?: boolean;
	// The panel can switch off that the drawing continues to the right edge of
	// the pane.
	extendable?: boolean;
	// What to draw and to hit. An unfinished drawing has fewer points.
	shape(
		points: readonly PricedPoint[],
		viewport: Pick<DrawingViewport, "formatPrice" | "pane">,
		settings: Pick<DrawingSettings, "extended">,
	): DrawingShape;
}

const onlyLines = (lines: ScreenLine[]): DrawingShape => ({
	area: null,
	axisPrices: [],
	dashedLines: [],
	labels: [],
	lines,
});

// Every kind of drawing, in the order of the menus of the groups.
export const drawingKinds: Record<ChartDrawingKind, DrawingKindDefinition> = {
	horizontal_line: {
		group: "lines",
		icon: IconMinus,
		label: "Horizontal line",
		pointCount: 1,
		priceOnly: true,
		shape: ([point], { pane }) => ({
			...onlyLines(
				point
					? [{ from: { x: 0, y: point.y }, to: { x: pane.width, y: point.y } }]
					: [],
			),
			axisPrices: point ? [point] : [],
		}),
	},
	segment: {
		group: "lines",
		icon: IconLine,
		label: "Trend line",
		pointCount: 2,
		shape: ([from, to]) => onlyLines(from && to ? [{ from, to }] : []),
	},
	ray: {
		group: "lines",
		icon: IconArrowUpRight,
		label: "Ray",
		pointCount: 2,
		shape: ([from, through], { pane }) =>
			onlyLines(from && through ? [rayLine(from, through, pane)] : []),
	},
	triangle_pattern: {
		group: "figures",
		icon: TrianglePatternIcon,
		label: "Triangle pattern",
		pointCount: 4,
		shape: trianglePatternShape,
	},
	fib_retracement: {
		group: "figures",
		icon: FibRetracementIcon,
		label: "Fib retracement",
		extendable: true,
		pointCount: 2,
		shape: fibRetracementShape,
	},
};
