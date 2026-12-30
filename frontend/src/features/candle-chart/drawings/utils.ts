import type { CandleInterval, ChartDrawing } from "@/api/generated/models";
import { chartIntervals } from "@/features/candle-chart/intervals";

// The drawings with one replaced, or added last when it is not there.
export function withDrawing(
	drawings: readonly ChartDrawing[],
	drawing: ChartDrawing,
): ChartDrawing[] {
	return drawings.some(({ id }) => id === drawing.id)
		? drawings.map((item) => (item.id === drawing.id ? drawing : item))
		: [...drawings, drawing];
}

export function withoutDrawing(
	drawings: readonly ChartDrawing[],
	id: string,
): ChartDrawing[] {
	return drawings.filter((drawing) => drawing.id !== id);
}

// The intervals in chart order with one switched on or off. The last one stays
// on.
export function withToggledInterval(
	intervals: CandleInterval[],
	toggled: CandleInterval,
): CandleInterval[] {
	const next = chartIntervals.filter(
		(interval) => intervals.includes(interval) !== (interval === toggled),
	);
	return next.length > 0 ? next : intervals;
}
