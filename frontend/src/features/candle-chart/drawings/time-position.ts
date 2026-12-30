import type { CandleInterval } from "@/api/generated/models";
import {
	itemAt,
	itemCount,
	itemIndexBefore,
} from "@/components/lightweight-chart";
import type { DrawingCandles } from "@/features/candle-chart/drawings/types";
import { candleIntervals } from "@/features/candle-chart/intervals";
import { candleOpenTime } from "@/features/candle-chart/utils";
import { shiftedUtcTime, utcUnitsBetween } from "@/utils/date-time-format";

// The API accepts times of these years.
const firstTime = Date.UTC(1970, 0, 1);
const lastTime = Date.UTC(2199, 11, 31);

// The position of the candle a time is inside: the loaded one, or before the
// first and after the last one the calendar candle.
export function timePosition(
	{ interval, slots }: DrawingCandles,
	time: string,
): number | null {
	const lastIndex = itemCount(slots) - 1;
	const first = itemAt(slots, 0);
	const last = itemAt(slots, lastIndex);
	if (first === undefined || last === undefined) return null;
	const { unit } = candleIntervals[interval];
	const open = candleOpenTime(time, interval);
	if (open < first.time) {
		return utcUnitsBetween(first.time * 1_000, open * 1_000, unit);
	}
	if (open > last.time) {
		return lastIndex + utcUnitsBetween(last.time * 1_000, open * 1_000, unit);
	}
	return itemIndexBefore(slots, open);
}

// The opening time of the candle at a position.
export function positionTime(
	{ interval, slots }: DrawingCandles,
	position: number,
): string | null {
	const lastIndex = itemCount(slots) - 1;
	const loadedIndex = Math.max(0, Math.min(position, lastIndex));
	const slot = itemAt(slots, loadedIndex);
	return slot === undefined
		? null
		: shiftTime(
				new Date(slot.time * 1_000).toISOString(),
				position - loadedIndex,
				interval,
			);
}

// A time moved by whole candles, which keeps its place inside the candle.
export function shiftTime(
	time: string,
	candles: number,
	interval: CandleInterval,
): string {
	if (candles === 0) return time;
	const shifted = shiftedUtcTime(time, candles, candleIntervals[interval].unit);
	return new Date(
		Math.max(firstTime, Math.min(shifted, lastTime)),
	).toISOString();
}
