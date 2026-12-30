import { useLayoutEffect, useRef } from "react";

import { useSeriesLifecycle } from "@/components/lightweight-chart";
import {
	createPriceMeasureTool,
	type PriceMeasureTool,
} from "@/features/candle-chart/price-measure-tool";

interface PriceMeasureProps {
	// The measuring tool is selected.
	armed: boolean;
	// A drawing tool is selected, so nothing is measured.
	blocked: boolean;
	// See createPriceMeasureTool.
	isClickTaken(): boolean;
	// Called when the tool disarms itself.
	onDisarm(): void;
	onMeasuringChange(measuring: boolean): void;
}

// Measures price changes between candles of the series; see
// createPriceMeasureTool.
export function PriceMeasure({
	armed,
	blocked,
	isClickTaken,
	onDisarm,
	onMeasuringChange,
}: PriceMeasureProps) {
	const parent = useSeriesLifecycle();
	// The tool reads the latest callbacks in its event handlers.
	const callbacksRef = useRef({ isClickTaken, onDisarm, onMeasuringChange });
	const toolRef = useRef<PriceMeasureTool | null>(null);

	useLayoutEffect(() => {
		const series = parent.api();
		const tool = createPriceMeasureTool({
			isClickTaken: () => callbacksRef.current.isClickTaken(),
			onDisarm: () => callbacksRef.current.onDisarm(),
			onMeasuringChange: (measuring) =>
				callbacksRef.current.onMeasuringChange(measuring),
		});
		series.attachPrimitive(tool);
		toolRef.current = tool;
		return () => {
			toolRef.current = null;
			if (parent.isRemoved) tool.detached();
			else series.detachPrimitive(tool);
		};
	}, [parent]);

	useLayoutEffect(() => {
		callbacksRef.current = { isClickTaken, onDisarm, onMeasuringChange };
		toolRef.current?.setArmed(armed);
		if (blocked) toolRef.current?.cancel();
	});

	return null;
}
