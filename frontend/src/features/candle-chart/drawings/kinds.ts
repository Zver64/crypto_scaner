import {
	IconArrowUpRight,
	IconLine,
	IconMinus,
	type Icon,
} from "@tabler/icons-react";

import type { ChartDrawingKind } from "@/api/generated/models";
import { rayLine } from "@/features/candle-chart/drawings/geometry";
import { trianglePatternShape } from "@/features/candle-chart/drawings/triangle-pattern";
import { TrianglePatternIcon } from "@/features/candle-chart/drawings/triangle-pattern-icon";
import type {
	DrawingShape,
	ScreenLine,
	ScreenPoint,
	ScreenSize,
} from "@/features/candle-chart/drawings/types";

interface DrawingKindDefinition {
	icon: Icon;
	label: string;
	pointCount: number;
	// The point is only a price: it is drawn in the middle of the pane, its
	// time never changes, and the price axis shows its price.
	priceOnly?: boolean;
	// What to draw and to hit. An unfinished drawing has fewer points.
	shape(points: readonly ScreenPoint[], pane: ScreenSize): DrawingShape;
}

const onlyLines = (lines: ScreenLine[]): DrawingShape => ({
	area: null,
	dashedLines: [],
	labels: [],
	lines,
});

// Every kind of drawing, in the order of the toolbar.
export const drawingKinds: Record<ChartDrawingKind, DrawingKindDefinition> = {
	horizontal_line: {
		icon: IconMinus,
		label: "Horizontal line",
		pointCount: 1,
		priceOnly: true,
		shape: ([point], { width }) =>
			onlyLines(
				point
					? [{ from: { x: 0, y: point.y }, to: { x: width, y: point.y } }]
					: [],
			),
	},
	segment: {
		icon: IconLine,
		label: "Segment",
		pointCount: 2,
		shape: ([from, to]) => onlyLines(from && to ? [{ from, to }] : []),
	},
	ray: {
		icon: IconArrowUpRight,
		label: "Ray",
		pointCount: 2,
		shape: ([from, through], pane) =>
			onlyLines(from && through ? [rayLine(from, through, pane)] : []),
	},
	triangle_pattern: {
		icon: TrianglePatternIcon,
		label: "Triangle pattern",
		pointCount: 4,
		shape: trianglePatternShape,
	},
};
