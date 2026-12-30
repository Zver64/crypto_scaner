import { alpha, isLightColor } from "@mantine/core";

import type { ChartDrawing, ChartDrawingColor } from "@/api/generated/models";
import { resolvedTheme } from "@/theme";

const { black, colors, white } = resolvedTheme;

export const drawingColors = {
	yellow: colors.yellow[6],
	blue: colors.blue[6],
	green: colors.green[6],
	red: colors.red[6],
	orange: colors.orange[6],
	violet: colors.violet[6],
	gray: colors.gray[6],
} satisfies Record<ChartDrawingColor, string>;

const areaOpacity = 0.15;

export const drawingAreaColors = {
	yellow: alpha(drawingColors.yellow, areaOpacity),
	blue: alpha(drawingColors.blue, areaOpacity),
	green: alpha(drawingColors.green, areaOpacity),
	red: alpha(drawingColors.red, areaOpacity),
	orange: alpha(drawingColors.orange, areaOpacity),
	violet: alpha(drawingColors.violet, areaOpacity),
	gray: alpha(drawingColors.gray, areaOpacity),
} satisfies Record<ChartDrawingColor, string>;

// The color of a text or an icon on a drawing color: white is hard to read on
// a light one.
export function drawingTextColor(color: ChartDrawingColor): string {
	return isLightColor(drawingColors[color]) ? black : white;
}

export const drawingWidths = [1, 2, 3, 4] as const;

export const newDrawingStyle = {
	color: "yellow",
	width: 2,
} satisfies Pick<ChartDrawing, "color" | "width">;

export const drawingHandleColor = white;

// Sizes and distances in pixels.
export const drawingHandleRadius = 5;
export const drawingHandleLineWidth = 2;
export const drawingLabelGap = 8;
export const drawingLabelPadding = 4;
export const drawingLabelRadius = 3;
export const drawingHitDistance = 6;
export const drawingSnapDistance = 8;
// The library cancels a click and scrolls from the same distance, measured
// along both axes together.
export const drawingDragDistance = 5;
export const drawingPasteOffset = 20;
export const drawingPanelGap = 12;
