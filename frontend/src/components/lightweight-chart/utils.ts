import equal from "fast-deep-equal";
import type { IRange, Time } from "lightweight-charts";

import type {
	ItemUpdate,
	SeriesItems,
} from "@/components/lightweight-chart/types";

// Items without an end that changes on its own.
export function seriesItems<T>(history: readonly T[]): SeriesItems<T> {
	return { end: [], history };
}

export function itemCount({ end, history }: SeriesItems<unknown>): number {
	return history.length + end.length;
}

export function itemAt<T>(
	{ end, history }: SeriesItems<T>,
	index: number,
): T | undefined {
	return index < history.length ? history[index] : end[index - history.length];
}

// The index of the item at a time, or -1.
export function itemIndex(
	items: SeriesItems<{ time: number }>,
	time: number,
): number {
	const index = firstIndex(items, (item) => item.time >= time);
	return itemAt(items, index)?.time === time ? index : -1;
}

// The index of the last item at a time or before it, or -1.
export function itemIndexBefore(
	items: SeriesItems<{ time: number }>,
	time: number,
): number {
	return firstIndex(items, (item) => item.time > time) - 1;
}

// The options whose values differ from the previous ones.
export function changedOptions<T extends object>(
	previous: T,
	next: T,
): Partial<T> {
	const changed: Partial<T> = {};
	for (const key of Object.keys(next) as (keyof T)[]) {
		if (!equal(previous[key], next[key])) changed[key] = next[key];
	}
	return changed;
}

// The items in a range of the logical positions position returns, with one
// more on each side, since what joins two items reaches over the edge.
export function itemsInRange<T>(
	items: SeriesItems<T>,
	position: (item: T) => number,
	range: IRange<number>,
): T[] {
	const from = firstIndex(items, (item) => position(item) >= range.from) - 1;
	const to = firstIndex(items, (item) => position(item) > range.to);
	const { end, history } = items;
	const offset = history.length;
	return [
		...history.slice(Math.max(0, from), to + 1),
		...end.slice(Math.max(0, from - offset), Math.max(0, to + 1 - offset)),
	];
}

// The index of the first item in order that has reached a position, or the
// number of items.
function firstIndex<T>(
	items: SeriesItems<T>,
	reached: (item: T) => boolean,
): number {
	let low = 0;
	let high = itemCount(items);
	while (low < high) {
		const middle = (low + high) >> 1;
		const item = itemAt(items, middle);
		if (item !== undefined && !reached(item)) low = middle + 1;
		else high = middle;
	}
	return low;
}

// The updates, in order, that bring a series from the previous items to the
// next ones, or null when all its data must be set. While the history stays,
// only the ends are compared; a new history is compared by value, and only its
// last item may differ, since updating many older items is slower than setting
// the data.
export function itemUpdates<T extends { time: Time }>(
	previous: SeriesItems<T>,
	next: SeriesItems<T>,
): ItemUpdate<T>[] | null {
	const previousCount = itemCount(previous);
	const count = itemCount(next);
	if (previousCount === 0) return count === 0 ? [] : null;
	const sameHistory = previous.history === next.history;
	if (count < previousCount || (!sameHistory && count > previousCount + 1)) {
		return null;
	}
	const updates: ItemUpdate<T>[] = [];
	for (
		let index = sameHistory ? next.history.length : 0;
		index < count;
		index++
	) {
		const before = itemAt(previous, index);
		const item = itemAt(next, index);
		if (item === undefined || equal(before, item)) continue;
		const historical = index < previousCount - 1;
		if (
			(historical && !sameHistory) ||
			(before !== undefined && !equal(before.time, item.time))
		) {
			return null;
		}
		updates.push({ historical, item });
	}
	return updates;
}
