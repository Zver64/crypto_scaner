import { useLayoutEffect, useRef } from "react";

import { useSeriesLifecycle } from "@/components/lightweight-chart";
import {
	createDrawingPrimitive,
	type DrawingPrimitive,
} from "@/features/candle-chart/drawings/drawing-primitive";
import type { DrawingEditor } from "@/features/candle-chart/drawings/editor";
import type { PanelAnchorStore } from "@/features/candle-chart/drawings/panel-anchor-store";
import type {
	ChartDrawings,
	DrawingCandles,
} from "@/features/candle-chart/drawings/types";

interface DrawingLayerProps extends DrawingCandles {
	drawings: ChartDrawings;
	editable: boolean;
	editor: DrawingEditor;
	panelAnchor: PanelAnchorStore;
}

// The drawings on the candles of the series; see createDrawingPrimitive.
export function DrawingLayer({
	drawings,
	editable,
	editor,
	interval,
	panelAnchor,
	slots,
}: DrawingLayerProps) {
	const parent = useSeriesLifecycle();
	const primitiveRef = useRef<DrawingPrimitive | null>(null);

	useLayoutEffect(() => {
		const series = parent.api();
		const primitive = createDrawingPrimitive(editor, panelAnchor);
		series.attachPrimitive(primitive);
		primitiveRef.current = primitive;
		return () => {
			primitiveRef.current = null;
			if (parent.isRemoved) primitive.detached();
			else series.detachPrimitive(primitive);
		};
	}, [editor, panelAnchor, parent]);

	useLayoutEffect(() => {
		editor.setInput({ drawings, editable, interval });
		primitiveRef.current?.setCandles({ interval, slots });
	});

	return null;
}
