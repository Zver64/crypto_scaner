import { Box } from "@mantine/core";
import { useElementSize } from "@mantine/hooks";
import { type ReactNode, useSyncExternalStore } from "react";

import { drawingPanelGap } from "@/features/candle-chart/drawings/config";
import { panelPosition } from "@/features/candle-chart/drawings/geometry";
import type { PanelAnchorStore } from "@/features/candle-chart/drawings/panel-anchor-store";

interface AnchoredPanelProps {
	anchor: PanelAnchorStore;
	children: ReactNode;
}

// Keeps a panel next to the selected drawing.
export function AnchoredPanel({ anchor, children }: AnchoredPanelProps) {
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
			{children}
		</Box>
	);
}
