/** Returns the leverages labelled under a leverage slider with this maximum. */
export function leverageScaleValues(max: number): number[] {
	const step = max / 4;
	return [1, step, step * 2, step * 3, max];
}
