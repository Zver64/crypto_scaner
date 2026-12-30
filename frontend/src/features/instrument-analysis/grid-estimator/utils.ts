/**
 * Returns the leverages labelled under a leverage slider with this maximum:
 * whole ones, as the slider selects, without repeats for a low maximum.
 */
export function leverageScaleValues(max: number): number[] {
	const step = max / 4;
	return [
		...new Set([1, ...[1, 2, 3, 4].map((part) => Math.round(step * part))]),
	].filter((value) => value >= 1);
}
