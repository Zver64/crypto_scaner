import type {
	IPrimitivePaneRenderer,
	IPrimitivePaneView,
	ISeriesPrimitive,
	SeriesAttachedParameter,
	Time,
} from "lightweight-charts";

import type { SeriesLegendContent } from "@/components/lightweight-chart/types";
import { legendPositions } from "@/components/lightweight-chart/utils";

export interface LegendPrimitive extends ISeriesPrimitive<Time> {
	setContent(content: SeriesLegendContent): void;
}

// Writes a legend in the top left corner of the pane of the series it is
// attached to, over the series and in the size of the chart's own text.
export function createLegendPrimitive(
	initialContent: SeriesLegendContent,
): LegendPrimitive {
	let content = initialContent;
	let host: SeriesAttachedParameter<Time> | null = null;

	const renderer: IPrimitivePaneRenderer = {
		draw: (target) =>
			target.useMediaCoordinateSpace(({ context, mediaSize }) => {
				if (host === null) return;
				const { groups, style } = content;
				const { fontSize } = host.chart.options().layout;
				const rowHeight = fontSize * style.lineHeight;
				context.font = `${fontSize}px ${style.fontFamily}`;
				context.textAlign = "left";
				context.textBaseline = "middle";
				const positions = legendPositions(
					groups.map((entries) =>
						entries.map(({ text }) => context.measureText(text).width),
					),
					mediaSize.width - style.left,
					rowHeight,
					style.gaps,
				);
				for (const [index, { color, text }] of groups.flat().entries()) {
					const position = positions[index];
					if (position === undefined) continue;
					context.fillStyle = color;
					context.fillText(
						text,
						style.left + position.x,
						style.top + position.y + rowHeight / 2,
					);
				}
			}),
	};
	const view: IPrimitivePaneView = {
		renderer: () => renderer,
		zOrder: () => "top",
	};
	const views = [view];

	return {
		attached(parameter) {
			host = parameter;
			// Attaching does not redraw the chart.
			parameter.requestUpdate();
		},
		detached() {
			host = null;
		},
		paneViews: () => views,
		setContent(next) {
			content = next;
			host?.requestUpdate();
		},
	};
}
