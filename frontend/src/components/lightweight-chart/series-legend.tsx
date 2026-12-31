import equal from "fast-deep-equal";
import { useLayoutEffect, useRef } from "react";

import { useSeriesLifecycle } from "@/components/lightweight-chart/context";
import {
	createLegendPrimitive,
	type LegendPrimitive,
} from "@/components/lightweight-chart/legend-primitive";
import type { SeriesLegendContent } from "@/components/lightweight-chart/types";

interface SeriesLegendProps {
	// Applied when it differs by value, so callers may build it on every render.
	content: SeriesLegendContent;
}

// A legend in the top left corner of the pane of the series. It follows the
// series to another pane and lets the pointer through.
export function SeriesLegend({ content }: SeriesLegendProps) {
	const parent = useSeriesLifecycle();
	// The content the primitive has: it is created with it.
	const contentRef = useRef(content);
	const primitiveRef = useRef<LegendPrimitive | null>(null);

	useLayoutEffect(() => {
		const series = parent.api();
		const primitive = createLegendPrimitive(contentRef.current);
		series.attachPrimitive(primitive);
		primitiveRef.current = primitive;
		return () => {
			primitiveRef.current = null;
			if (!parent.isRemoved) series.detachPrimitive(primitive);
		};
	}, [parent]);

	useLayoutEffect(() => {
		if (equal(contentRef.current, content)) return;
		contentRef.current = content;
		primitiveRef.current?.setContent(content);
	});

	return null;
}
