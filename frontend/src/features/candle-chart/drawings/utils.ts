import type { ChartDrawing } from "@/api/generated/models";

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
