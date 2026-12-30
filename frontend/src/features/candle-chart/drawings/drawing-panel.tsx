import {
	ActionIcon,
	Box,
	ColorSwatch,
	Group,
	Paper,
	Stack,
} from "@mantine/core";
import { IconCheck, IconTrash } from "@tabler/icons-react";

import { type ChartDrawing, ChartDrawingColor } from "@/api/generated/models";
import {
	drawingColors,
	drawingTextColor,
	drawingWidths,
} from "@/features/candle-chart/drawings/config";
import type { DrawingEditor } from "@/features/candle-chart/drawings/editor";
import { withToggledInterval } from "@/features/candle-chart/drawings/utils";
import {
	candleIntervals,
	chartIntervals,
} from "@/features/candle-chart/intervals";

interface DrawingPanelProps {
	drawing: ChartDrawing;
	editor: DrawingEditor;
	// Larger buttons, in two rows of eight that fit the width of a small phone.
	forFinger: boolean;
	locked: boolean;
}

const colors = Object.values(ChartDrawingColor);

// The settings of the selected drawing.
export function DrawingPanel({
	drawing,
	editor,
	forFinger,
	locked,
}: DrawingPanelProps) {
	const gap = forFinger ? 6 : 4;
	const buttonSize = forFinger ? 36 : undefined;
	const smallButtonSize = forFinger ? 36 : 20;
	const widthButtons = drawingWidths.map((lineWidth) => (
		<ActionIcon
			aria-label={`Width ${lineWidth}`}
			key={lineWidth}
			onClick={() => editor.change({ width: lineWidth })}
			size={buttonSize}
			variant={lineWidth === drawing.width ? "filled" : "subtle"}
		>
			<Box h={lineWidth} style={{ background: "currentColor" }} w={14} />
		</ActionIcon>
	));
	return (
		<Paper p={4} shadow="md" withBorder>
			<Stack gap={gap}>
				<Group gap={gap} wrap="nowrap">
					{colors.map((color) => (
						<ColorSwatch
							aria-label={`Color ${color}`}
							color={drawingColors[color]}
							component="button"
							key={color}
							onClick={() => editor.change({ color })}
							size={smallButtonSize}
							style={{ color: drawingTextColor(color), cursor: "pointer" }}
							type="button"
						>
							{color === drawing.color ? <IconCheck size={12} /> : null}
						</ColorSwatch>
					))}
					{forFinger ? null : widthButtons}
					<ActionIcon
						aria-label="Delete"
						color="red"
						disabled={locked}
						onClick={() => editor.remove()}
						size={buttonSize}
						variant="subtle"
					>
						<IconTrash size={16} />
					</ActionIcon>
				</Group>
				<Group gap={gap} wrap="nowrap">
					{forFinger ? widthButtons : null}
					{chartIntervals.map((interval) => {
						const { label, letter } = candleIntervals[interval];
						return (
							<ActionIcon
								aria-label={label}
								fz="xs"
								key={interval}
								onClick={() =>
									editor.change({
										intervals: withToggledInterval(drawing.intervals, interval),
									})
								}
								size={smallButtonSize}
								variant={
									drawing.intervals.includes(interval) ? "filled" : "subtle"
								}
							>
								{letter}
							</ActionIcon>
						);
					})}
				</Group>
			</Stack>
		</Paper>
	);
}
