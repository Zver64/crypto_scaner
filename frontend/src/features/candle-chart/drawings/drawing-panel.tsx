import {
	ActionIcon,
	Box,
	ColorSwatch,
	Group,
	Paper,
	Stack,
} from "@mantine/core";
import { useElementSize } from "@mantine/hooks";
import { IconCheck, IconTrash } from "@tabler/icons-react";
import { useSyncExternalStore } from "react";

import { type ChartDrawing, ChartDrawingColor } from "@/api/generated/models";
import {
	drawingColors,
	drawingPanelGap,
	drawingTextColor,
	drawingWidths,
} from "@/features/candle-chart/drawings/config";
import type { DrawingEditor } from "@/features/candle-chart/drawings/editor";
import { panelPosition } from "@/features/candle-chart/drawings/geometry";
import type { PanelAnchorStore } from "@/features/candle-chart/drawings/panel-anchor-store";
import { withToggledInterval } from "@/features/candle-chart/drawings/utils";
import {
	candleIntervals,
	chartIntervals,
} from "@/features/candle-chart/intervals";

interface DrawingPanelProps {
	anchor: PanelAnchorStore;
	drawing: ChartDrawing;
	editor: DrawingEditor;
	locked: boolean;
}

const colors = Object.values(ChartDrawingColor);

// The settings of the selected drawing, next to it.
export function DrawingPanel({
	anchor,
	drawing,
	editor,
	locked,
}: DrawingPanelProps) {
	const place = useSyncExternalStore(anchor.subscribe, anchor.get, anchor.get);
	const { height, ref, width } = useElementSize();
	// The selected drawing is outside the visible part of the chart.
	if (place === null) return null;
	const { left, top } = panelPosition(
		place.box,
		place.pane,
		{ height, width },
		drawingPanelGap,
	);
	return (
		<Box
			left={left}
			pos="absolute"
			ref={ref}
			// Hidden until its size, which its place depends on, is known.
			style={{ visibility: width > 0 ? undefined : "hidden", zIndex: 4 }}
			top={top}
			w="max-content"
		>
			<Paper p={4} shadow="md" withBorder>
				<Stack gap={4}>
					<Group gap={4} wrap="nowrap">
						{colors.map((color) => (
							<ColorSwatch
								aria-label={`Color ${color}`}
								color={drawingColors[color]}
								component="button"
								key={color}
								onClick={() => editor.change({ color })}
								size={20}
								style={{ color: drawingTextColor(color), cursor: "pointer" }}
								type="button"
							>
								{color === drawing.color ? <IconCheck size={12} /> : null}
							</ColorSwatch>
						))}
						{drawingWidths.map((lineWidth) => (
							<ActionIcon
								aria-label={`Width ${lineWidth}`}
								key={lineWidth}
								onClick={() => editor.change({ width: lineWidth })}
								variant={lineWidth === drawing.width ? "filled" : "subtle"}
							>
								<Box
									h={lineWidth}
									style={{ background: "currentColor" }}
									w={14}
								/>
							</ActionIcon>
						))}
						<ActionIcon
							aria-label="Delete"
							color="red"
							disabled={locked}
							onClick={() => editor.remove()}
							variant="subtle"
						>
							<IconTrash size={16} />
						</ActionIcon>
					</Group>
					<Group gap={4} wrap="nowrap">
						{chartIntervals.map((interval) => {
							const { label, letter } = candleIntervals[interval];
							return (
								<ActionIcon
									aria-label={label}
									fz="xs"
									key={interval}
									onClick={() =>
										editor.change({
											intervals: withToggledInterval(
												drawing.intervals,
												interval,
											),
										})
									}
									size={20}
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
		</Box>
	);
}
