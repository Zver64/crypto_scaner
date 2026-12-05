import { useLayoutEffect, useRef } from "react";

import { useSeriesLifecycle } from "@/components/lightweight-chart";
import {
	createPriceMeasureTool,
	type PriceMeasureTool,
} from "@/features/candle-chart/price-measure-tool";

interface PriceMeasureProps {
	// The measuring tool is selected.
	armed: boolean;
	// Called when the tool disarms itself.
	onDisarm(): void;
}

// Measures price changes between candles of the series; see
// createPriceMeasureTool.
export function PriceMeasure({ armed, onDisarm }: PriceMeasureProps) {
	const parent = useSeriesLifecycle();
	// The tool reads the latest callback in its event handlers.
	const onDisarmRef = useRef(onDisarm);
	const toolRef = useRef<PriceMeasureTool | null>(null);

	useLayoutEffect(() => {
		const series = parent.api();
		const tool = createPriceMeasureTool({
			onDisarm: () => onDisarmRef.current(),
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
		onDisarmRef.current = onDisarm;
		toolRef.current?.setArmed(armed);
	});

	return null;
}
