import { alpha } from "@mantine/core";
import equal from "fast-deep-equal";
import type {
	AutoscaleInfo,
	AutoscaleInfoProvider,
	IRange,
	LineData,
	PriceFormatCustom,
	UTCTimestamp,
} from "lightweight-charts";

import {
	CandleInterval,
	type ChartAreaPoint,
	type ChartAreaShape,
	type ChartIndicatorLevel,
	type ChartIndicatorScale,
	type ChartLinePoint,
	type ChartLineShape,
	type ChartMarker as ChartMarkerPoint,
	type ChartMarkersShape,
	type ChartPane,
	type ChartSegment,
	type ChartSegmentsShape,
} from "@/api/generated/models";
import {
	itemAt,
	itemCount,
	scaleUnit,
	type SeriesFillPoint,
	type SeriesItems,
} from "@/components/lightweight-chart";
import {
	areaFillOpacity,
	entryMarkerOptions,
	exitMarkerOptions,
	lineGapColor,
	markMarkerOptions,
	shapeMarkerPositions,
	volumeColors,
} from "@/features/candle-chart/config";
import {
	dayTimeFormat,
	hourTimeFormat,
	monthTimeFormat,
} from "@/features/candle-chart/constants";
import {
	candleIntervals,
	chartIntervals,
} from "@/features/candle-chart/intervals";
import type {
	ChartCandle,
	ChartCandleSlot,
	ChartEnd,
	ChartIndicatorSlot,
	ChartLegendItem,
	ChartLineData,
	ChartLineShapeData,
	ChartLineSlot,
	ChartMarker,
	ChartMarkersShapeData,
	ChartMinMax,
	ChartMinMaxMarkerOptions,
	ChartPaneData,
	ChartPaneLegend,
	ChartParts,
	ChartSegmentsShapeData,
	ChartSeriesData,
	ChartSeriesHistory,
	ChartShapeData,
	ChartShapeEnd,
	ChartShapeHistory,
	ChartShapePlace,
	ChartTradeMarkers,
	ChartUnits,
	ChartVolumeSlot,
	ComparedCandles,
	PriceCandle,
	ValueResolution,
} from "@/features/candle-chart/types";
import { formatNumber, formatShortNumber } from "@/utils/number-format";
import {
	displayedPercentSign,
	formatRangePercent,
} from "@/utils/range-percent";

// The chart-ready data of a chart, created by its source: candle slots with
// whitespace for missing candles, volume bars, the panes, and every shape
// aligned with the slots, so what lies before the first candle is dropped. The
// drawn history of the previous data is reused while the chart keeps its
// history, so a new price draws only the end. The panes of the previous data
// keep their autoscale while their scales do not change.
export function createChartSeriesData(
	{ end = emptyEnd(), history: source }: ChartParts,
	interval: CandleInterval,
	previous?: ChartSeriesData,
): ChartSeriesData {
	const history =
		previous?.history.source === source
			? previous.history
			: createSeriesHistory(source, interval, previous?.panes ?? []);
	const slots = createCandlestickData(
		end.candles,
		interval,
		source.candles.at(-1)?.open_time,
	);
	const priceResolution = resolutionOf(
		Math.min(history.smallestPrice, smallestPrice(slots)),
	);
	const endTimes = candleTimes(slots);
	const hasCandle = (time: UTCTimestamp) =>
		endTimes.has(time) || history.candleTimes.has(time);
	const shapes = history.shapes.map(({ draw, id }) =>
		draw({
			hasCandle,
			priceResolution,
			shape: end.shapes.find((shape) => shape.id === id),
			slots,
		}),
	);
	const markers = shapes.flatMap((shape) =>
		shape.kind === "markers" ? [shape] : [],
	);
	const sameMarkers =
		previous?.markers.length === markers.length &&
		markers.every((shape, index) => shape === previous.markers[index]);
	return {
		candles: { end: slots, history: history.candles },
		history,
		markers: sameMarkers ? previous.markers : markers,
		panes: history.panes,
		priceResolution,
		shapes,
		units: chartUnits(
			Math.max(history.largestVolume, largestVolume(end.candles)),
			history.panes,
			shapes,
		),
		volumes: {
			end: createVolumeData(slots, end.candles, volumeColors),
			history: history.volumes,
		},
	};
}

// The unit of each scale, by everything drawn on it.
function chartUnits(
	volume: number,
	panes: readonly ChartPaneData[],
	shapes: readonly ChartShapeData[],
): ChartUnits {
	const largestOf = (drawn: readonly ChartShapeData[]) =>
		largestMagnitude(
			drawn.flatMap((shape) => (shape.kind === "area" ? [] : [shape.largest])),
		);
	return {
		panes: panes.map(({ scale }, index) =>
			scaleUnit(
				Math.max(
					largestMagnitude(scale.levels.map(({ value }) => value)),
					largestOf(shapes.filter(({ pane }) => pane === index + 1)),
				),
			),
		),
		volume: scaleUnit(
			Math.max(
				volume,
				largestOf(shapes.filter(({ placement }) => placement === "volume")),
			),
		),
	};
}

// The unit of the scale a shape is drawn on.
export function shapeUnit(
	{ panes, volume }: ChartUnits,
	{ pane, placement }: ChartShapePlace,
): number {
	switch (placement) {
		case "overlay":
			return 1;
		case "pane":
			return panes[pane - 1] ?? 1;
		case "volume":
			return volume;
	}
}

function largestVolume(candles: readonly PriceCandle[]): number {
	return largestMagnitude(candles.map(({ volume }) => volume));
}

function emptyEnd(): ChartEnd {
	return { candles: [], shapes: [] };
}

function createSeriesHistory(
	source: ChartParts["history"],
	interval: CandleInterval,
	previousPanes: readonly ChartPaneData[],
): ChartSeriesHistory {
	const slots = createCandlestickData(source.candles, interval);
	const times = candleTimes(slots);
	const panes = createChartPanes(source.panes, previousPanes);
	// The first line of each pane draws its levels.
	const leveled = new Set<number>();
	const shapes = source.shapes.flatMap((shape): ChartShapeHistory[] => {
		const place = shapePlace(shape, panes);
		if (!place) return [];
		const { id } = shape;
		switch (shape.kind) {
			case "line": {
				const levels =
					place.pane > 0 && !leveled.has(place.pane)
						? (panes[place.pane - 1]?.scale.levels ?? [])
						: [];
				leveled.add(place.pane);
				return [{ draw: lineShapeDrawer(slots, shape, place, levels), id }];
			}
			case "area":
				return [{ draw: areaShapeDrawer(slots, shape, place), id }];
			case "markers":
				return [{ draw: markersShapeDrawer(shape, place), id }];
			case "segments":
				return [{ draw: segmentsShapeDrawer(times, shape, place), id }];
		}
		return [];
	});
	return {
		candles: slots,
		candleTimes: times,
		largestVolume: largestVolume(source.candles),
		panes,
		shapes,
		smallestPrice: smallestPrice(slots),
		source,
		volumes: createVolumeData(slots, source.candles, volumeColors),
	};
}

function candleTimes(slots: readonly ChartCandleSlot[]): Set<UTCTimestamp> {
	return new Set(slots.flatMap((slot) => ("open" in slot ? [slot.time] : [])));
}

// The panes below the candles; a pane of the previous data with the same key
// and scale is kept, with its autoscale.
function createChartPanes(
	panes: readonly ChartPane[],
	previous: readonly ChartPaneData[],
): ChartPaneData[] {
	return panes.map(
		({ key, scale }) =>
			previous.find((pane) => pane.key === key && equal(pane.scale, scale)) ?? {
				autoscaleInfoProvider: paneScaleProvider(scale),
				key,
				scale,
			},
	);
}

// Where a shape is drawn; a shape in a pane the page does not have is not
// drawn.
function shapePlace(
	{ pane, placement }: Pick<ChartLineShape, "pane" | "placement">,
	panes: readonly ChartPaneData[],
): ChartShapePlace | undefined {
	if (placement !== "pane") return { pane: 0, placement };
	const index = panes.findIndex(({ key }) => key === pane);
	const found = panes[index];
	return found
		? {
				autoscaleInfoProvider: found.autoscaleInfoProvider,
				pane: index + 1,
				placement,
			}
		: undefined;
}

// Draws a line aligned with the candle slots. The first point of the end may
// not be joined to the last point of the history, which changes how that point
// is drawn, so the end starts at it.
function lineShapeDrawer(
	slots: readonly ChartCandleSlot[],
	{ color, id, indicator, points, title }: ChartLineShape,
	place: ChartShapePlace,
	levels: readonly ChartIndicatorLevel[],
): ChartShapeHistory["draw"] {
	const drawn = lineSlots(slots, points);
	let last = drawn.length - 1;
	while (last >= 0 && !("value" in drawn[last])) last--;
	const history = drawn.slice(0, last < 0 ? drawn.length : last);
	const [lastPoint, ...rest] = drawn.slice(history.length);
	const values = slotValues(drawn);
	const largest = largestMagnitude(values);
	const smallest = smallestMagnitude(values);
	return ({ priceResolution, shape, slots: endSlots }) => {
		const endPoints = shape?.kind === "line" ? shape.points : [];
		const end = lineSlots(endSlots, endPoints);
		const endValues = slotValues(end);
		const joined =
			lastPoint && "value" in lastPoint && endPoints[0]?.break
				? { ...lastPoint, gap: true as const }
				: lastPoint;
		return {
			...place,
			color,
			data: { end: joined ? [joined, ...rest, ...end] : end, history },
			id,
			indicator,
			kind: "line",
			largest: Math.max(largest, largestMagnitude(endValues)),
			levels,
			// Overlays are drawn on the candles' scale, so only other lines have
			// a resolution of their own.
			resolution:
				place.placement === "overlay"
					? priceResolution
					: resolutionOf(Math.min(smallest, smallestMagnitude(endValues))),
			title,
		};
	};
}

// Points on the candle slots. A point that is not joined to the point before
// leaves a gap after that point.
function lineSlots(
	slots: readonly ChartCandleSlot[],
	points: readonly ChartLinePoint[],
): ChartLineSlot[] {
	const byTime = new Map<UTCTimestamp, ChartLineSlot>();
	points.forEach(({ color, time, value }, index) => {
		const slot = { time: toUtcTimestamp(time), value };
		byTime.set(slot.time, {
			...slot,
			...(color === undefined ? {} : { color }),
			...(points[index + 1]?.break ? { gap: true } : {}),
		});
	});
	return slots.map(({ time }) => byTime.get(time) ?? { time });
}

// The values of the slots that have one.
function slotValues(slots: readonly ChartIndicatorSlot[]): number[] {
	return slots.flatMap((slot) => ("value" in slot ? [slot.value] : []));
}

// The data of a line as drawn: point colors resolved, and the joins it
// leaves out transparent.
export function lineSeriesData(
	slots: readonly ChartLineSlot[],
	themeColor: (color: string) => string,
): ChartIndicatorSlot[] {
	const resolved = resolveOnce(themeColor);
	return slots.map((slot) => {
		if (!("value" in slot)) return slot;
		const { color, gap, time, value } = slot;
		if (gap) return { color: lineGapColor, time, value };
		return color === undefined ? slot : { color: resolved(color), time, value };
	});
}

// Resolves each distinct color once, since the many points of a shape share a
// few colors.
function resolveOnce(
	resolve: (color: string) => string,
): (color: string) => string {
	const resolved = new Map<string, string>();
	return (color) => {
		const known = resolved.get(color);
		if (known !== undefined) return known;
		const value = resolve(color);
		resolved.set(color, value);
		return value;
	};
}

// Draws an area aligned with the candle slots, with its values as the data of
// the series it lies on.
function areaShapeDrawer(
	slots: readonly ChartCandleSlot[],
	{ id, points }: ChartAreaShape,
	place: ChartShapePlace,
): ChartShapeHistory["draw"] {
	const history = areaSlots(slots, points);
	return ({ shape, slots: endSlots }) => {
		const end = areaSlots(endSlots, shape?.kind === "area" ? shape.points : []);
		return {
			...place,
			id,
			kind: "area",
			points: { end: end.points, history: history.points },
			values: { end: end.values, history: history.values },
		};
	};
}

function areaSlots(
	slots: readonly ChartCandleSlot[],
	points: readonly ChartAreaPoint[],
) {
	const byTime = new Map(
		points.map((point) => [toUtcTimestamp(point.time), point]),
	);
	return {
		points: slots.map(({ time }): SeriesFillPoint => {
			const point = byTime.get(time);
			return point
				? { base: point.base, color: point.color, time, value: point.value }
				: { time };
		}),
		values: slots.map(({ time }): ChartIndicatorSlot => {
			const point = byTime.get(time);
			return point ? { time, value: point.value } : { time };
		}),
	};
}

// The fill of an area as drawn: translucent in the resolved color of each
// point.
export function areaFillPoints(
	points: readonly SeriesFillPoint[],
	themeColor: (color: string) => string,
): SeriesFillPoint[] {
	const fillColor = resolveOnce((color) =>
		alpha(themeColor(color), areaFillOpacity),
	);
	return points.map((point) =>
		"value" in point ? { ...point, color: fillColor(point.color) } : point,
	);
}

// Draws markers on the candle slots, split into those on a line and those on
// the candles. A marker on a candle the slots do not have is not drawn. The end
// may add markers to candles of the history, so the lists are created again,
// but only when the markers of the end change.
function markersShapeDrawer(
	{ color, id, indicator, points, position, title }: ChartMarkersShape,
	place: ChartShapePlace,
): ChartShapeHistory["draw"] {
	const history = points.map(markerPoint);
	const draw = redrawnOnChange(
		(
			endPoints: readonly ChartMarkerPoint[],
			hasCandle: ChartShapeEnd["hasCandle"],
		): ChartMarkersShapeData => {
			const values = new Map<UTCTimestamp, number>();
			const onLine: LineData<UTCTimestamp>[] = [];
			const onCandles: UTCTimestamp[] = [];
			for (const point of [...history, ...endPoints.map(markerPoint)]) {
				const { lineValue, time, value } = point;
				if (!hasCandle(time) || values.has(time)) continue;
				values.set(time, value);
				if (lineValue === undefined) onCandles.push(time);
				else onLine.push({ time, value: lineValue });
			}
			const lineValues = slotValues(onLine);
			return {
				...place,
				color,
				id,
				indicator,
				kind: "markers",
				largest: largestMagnitude(lineValues),
				onCandles: onCandles.sort((first, second) => first - second),
				onLine: onLine.sort((first, second) => first.time - second.time),
				position: shapeMarkerPositions[position],
				resolution: valueResolution(lineValues),
				title,
				values,
			};
		},
	);
	return ({ hasCandle, shape }) =>
		draw(shape?.kind === "markers" ? shape.points : [], hasCandle);
}

function markerPoint({ line_value, time, value }: ChartMarkerPoint) {
	return { lineValue: line_value, time: toUtcTimestamp(time), value };
}

// Keeps what was drawn while the items of the end stay equal by value. Items
// lie on candles of the chart they arrive with, so later candles do not change
// what they draw.
function redrawnOnChange<T, R>(
	draw: (items: readonly T[], hasCandle: ChartShapeEnd["hasCandle"]) => R,
): typeof draw {
	let last: { drawn: R; items: readonly T[] } | undefined;
	return (items, hasCandle) => {
		if (!last || !equal(last.items, items)) {
			last = { drawn: draw(items, hasCandle), items };
		}
		return last.drawn;
	};
}

// The markers drawn on a line, in the resolved color of their shape.
export function lineMarkers(
	{ color, onLine, position }: ChartMarkersShapeData,
	themeColor: (color: string) => string,
): ChartMarker[] {
	return onLine.map(({ time }) =>
		shapeMarker(time, color, position, themeColor),
	);
}

// Draws segments on the candle slots as the data of one line series. The first
// segment of the end may leave a gap after the last point of the history, so
// the end starts at that point.
function segmentsShapeDrawer(
	candles: ReadonlySet<UTCTimestamp>,
	{ color, id, segments }: ChartSegmentsShape,
	place: ChartShapePlace,
): ChartShapeHistory["draw"] {
	const points = joinSegments([], segments, (time) => candles.has(time));
	const history = points.slice(0, -1);
	const last = points.slice(-1);
	const values = slotValues(history);
	const largest = largestMagnitude(values);
	const smallest = smallestMagnitude(values);
	const draw = redrawnOnChange(
		(
			endSegments: readonly ChartSegment[],
			hasCandle: ChartShapeEnd["hasCandle"],
		): ChartSegmentsShapeData => {
			const end = joinSegments(last, endSegments, hasCandle);
			const endValues = slotValues(end);
			return {
				...place,
				color,
				data: { end, history },
				id,
				kind: "segments",
				largest: Math.max(largest, largestMagnitude(endValues)),
				resolution: resolutionOf(
					Math.min(smallest, smallestMagnitude(endValues)),
				),
			};
		},
	);
	return ({ hasCandle, shape }) =>
		draw(shape?.kind === "segments" ? shape.segments : [], hasCandle);
}

// The line through points continued by segments. A segment with a point on a
// candle the slots do not have, or starting before the end of the one before,
// is not drawn.
function joinSegments(
	points: readonly LineData<UTCTimestamp>[],
	segments: readonly ChartSegment[],
	hasCandle: ChartShapeEnd["hasCandle"],
): LineData<UTCTimestamp>[] {
	const data = [...points];
	for (const segment of segments) {
		const start = {
			time: toUtcTimestamp(segment.from.time),
			value: segment.from.value,
		};
		const end = {
			time: toUtcTimestamp(segment.to.time),
			value: segment.to.value,
		};
		const last = data.at(-1);
		if (
			!hasCandle(start.time) ||
			!hasCandle(end.time) ||
			(last && start.time < last.time)
		)
			continue;
		if (last?.time !== start.time) {
			if (last) data[data.length - 1] = { ...last, color: lineGapColor };
			data.push(start);
		}
		data.push(end);
	}
	return data;
}

export function toUtcTimestamp(value: string): UTCTimestamp {
	return (Date.parse(value) / 1_000) as UTCTimestamp;
}

// The slots of candles, with whitespace for the candles missing between them
// and after the candle opened at after.
export function createCandlestickData(
	candles: readonly PriceCandle[],
	interval: CandleInterval,
	after?: string,
): ChartCandleSlot[] {
	const data: ChartCandleSlot[] = [];
	for (let index = 0; index < candles.length; index++) {
		const candle = candles[index];
		if (!candle) continue;
		const before = index > 0 ? candles[index - 1]?.open_time : after;
		if (before !== undefined) {
			let missing = nextCandleOpen(before, interval);
			for (
				let count = 0;
				Date.parse(missing) < Date.parse(candle.open_time) && count < 500;
				count++
			) {
				data.push({ time: toUtcTimestamp(missing) });
				missing = nextCandleOpen(missing, interval);
			}
		}
		data.push({
			close: candle.close,
			high: candle.high,
			low: candle.low,
			open: candle.open,
			time: toUtcTimestamp(candle.open_time),
		});
	}
	return data;
}

// Selects the close prices of another instrument's candles on the candle slots
// of the chart; candles without a slot are dropped, so the line adds no bars.
// The line keeps its reference while the slots and candles do, and the part
// before the end of both is created once per history and start of the compared
// end, which an update of an empty chart moves.
export function createComparisonLineSelector() {
	let history: ReturnType<typeof createComparisonHistory> | undefined;
	let last:
		| {
				chart: ComparedCandles;
				line: ChartLineData;
				slots: SeriesItems<ChartCandleSlot>;
		  }
		| undefined;
	return (
		slots: SeriesItems<ChartCandleSlot>,
		chart: ComparedCandles,
	): ChartLineData => {
		if (last?.slots === slots && last.chart === chart) return last.line;
		if (
			history?.slots !== slots.history ||
			history.candles !== chart.history.candles ||
			history.changing !== chart.end.candles[0]?.open_time
		) {
			history = createComparisonHistory(slots.history, chart);
		}
		const { closes, data, rest, smallest } = history;
		const endCloses = closesByTime(chart.end.candles);
		const line = {
			data: {
				end: closeSlots(
					[...rest, ...slots.end],
					(time) => endCloses.get(time) ?? closes.get(time),
				),
				history: data,
			},
			resolution: resolutionOf(
				Math.min(smallest, smallestMagnitude(endCloses.values())),
			),
		};
		last = { chart, line, slots };
		return line;
	};
}

// The compared prices on the slots of the history. The ends of the two charts
// may start at different candles, so rest holds the slots of the history the
// end of the compared candles may still change.
function createComparisonHistory(
	slots: readonly ChartCandleSlot[],
	{ end, history: { candles } }: ComparedCandles,
) {
	const closes = closesByTime(candles);
	const changing = end.candles[0]?.open_time;
	const since =
		changing === undefined
			? Number.POSITIVE_INFINITY
			: toUtcTimestamp(changing);
	const kept = slots.filter(({ time }) => time < since);
	return {
		candles,
		changing,
		closes,
		data: closeSlots(kept, (time) => closes.get(time)),
		rest: slots.slice(kept.length),
		slots,
		smallest: smallestMagnitude(closes.values()),
	};
}

function closesByTime(candles: readonly PriceCandle[]) {
	return new Map(
		candles.map(({ close, open_time }) => [toUtcTimestamp(open_time), close]),
	);
}

function closeSlots(
	slots: readonly ChartCandleSlot[],
	closeAt: (time: UTCTimestamp) => number | undefined,
): ChartIndicatorSlot[] {
	return slots.map(({ time }) => {
		const value = closeAt(time);
		return value === undefined ? { time } : { time, value };
	});
}

// Aggregate trades once per selection/interval. Each source interval owns its
// selector; candle arrays with only OHLC changes reuse the marker array.
export function createMarkerDataSelector(
	{ entries, exits, marks = [], groups = [] }: ChartTradeMarkers,
	interval: CandleInterval,
) {
	const entryCounts = countByCandle(entries, interval);
	const exitCounts = countByCandle(exits, interval);
	const markCounts = countByCandle(marks, interval);
	const groupedCounts = groups.map(({ times, options }) => ({
		counts: countByCandle(times, interval),
		options,
	}));
	let previous: readonly ChartCandleSlot[] = [];
	let result: ChartMarker[] = [];
	return (data: readonly ChartCandleSlot[]): ChartMarker[] => {
		if (
			data.length === previous.length &&
			data.every((slot, index) => {
				const old = previous[index];
				return (
					old !== undefined &&
					old.time === slot.time &&
					"open" in old === "open" in slot
				);
			})
		) {
			return result;
		}
		previous = data;
		result = data.flatMap((slot) =>
			"open" in slot
				? [
						...candleMarker(
							entryMarkerOptions,
							entryCounts.get(slot.time),
							slot.time,
						),
						...candleMarker(
							exitMarkerOptions,
							exitCounts.get(slot.time),
							slot.time,
						),
						...candleMarker(
							markMarkerOptions,
							markCounts.get(slot.time),
							slot.time,
						),
						...groupedCounts.flatMap(({ counts, options }) =>
							candleMarker(options, counts.get(slot.time), slot.time),
						),
					]
				: [],
		);
		return result;
	};
}

// Everything marked on the candles: the markers of the source, such as the
// trades of a backtest, and the markers of shapes drawn on the candles. One
// series stacks only the markers of one ascending list, so they are merged;
// without such shape markers the markers of the source are returned as they
// are.
export function createCandleMarkers(
	markers: readonly ChartMarker[] | undefined,
	shapes: readonly ChartMarkersShapeData[],
	themeColor: (color: string) => string,
): readonly ChartMarker[] | undefined {
	const shapeMarkers = shapes.flatMap((shape) =>
		shape.onCandles.map((time) =>
			shapeMarker(time, shape.color, shape.position, themeColor),
		),
	);
	if (shapeMarkers.length === 0) return markers;
	return [...(markers ?? []), ...shapeMarkers].sort(
		(first, second) => first.time - second.time,
	);
}

function shapeMarker(
	time: UTCTimestamp,
	color: string,
	position: ChartMarker["position"],
	themeColor: (color: string) => string,
): ChartMarker {
	return { color: themeColor(color), position, shape: "circle", time };
}

function countByCandle(
	times: readonly string[],
	interval: CandleInterval,
): Map<number, number> {
	const counts = new Map<number, number>();
	for (const time of times) {
		const open = candleOpenTime(time, interval);
		counts.set(open, (counts.get(open) ?? 0) + 1);
	}
	return counts;
}

function candleMarker(
	options: Omit<ChartMarker, "time">,
	count: number | undefined,
	time: UTCTimestamp,
): ChartMarker[] {
	if (count === undefined) return [];
	return [
		count > 1
			? { ...options, text: String(count), time }
			: { ...options, time },
	];
}

// Open time of the candle containing the given time, on the exchange's UTC
// boundaries: weeks start on Monday, months on the first day.
export function candleOpenTime(
	value: string,
	interval: CandleInterval,
): UTCTimestamp {
	const date = new Date(value);
	if (interval === CandleInterval["1h"]) {
		date.setUTCMinutes(0, 0, 0);
		return (date.getTime() / 1_000) as UTCTimestamp;
	}
	date.setUTCHours(0, 0, 0, 0);
	if (interval === CandleInterval["1w"]) {
		date.setUTCDate(date.getUTCDate() - ((date.getUTCDay() + 6) % 7));
	} else if (interval === CandleInterval["1M"]) {
		date.setUTCDate(1);
	}
	return (date.getTime() / 1_000) as UTCTimestamp;
}

function createVolumeData(
	data: readonly ChartCandleSlot[],
	candles: readonly PriceCandle[],
	colors: { down: string; up: string },
): ChartVolumeSlot[] {
	const volumes = new Map(
		candles.map((candle) => [toUtcTimestamp(candle.open_time), candle]),
	);
	return data.map(({ time }) => {
		const candle = volumes.get(time);
		return candle === undefined
			? { time }
			: {
					color: candle.close >= candle.open ? colors.up : colors.down,
					time,
					value: candle.volume,
				};
	});
}

// The index of the rightmost visible candle, or of the last candle before the
// visible range is known; -1 without a candle.
export function lastVisibleCandleIndex(
	data: SeriesItems<ChartCandleSlot>,
	range: IRange<number> | null,
): number {
	const last = itemCount(data) - 1;
	for (
		let index = range === null ? last : Math.min(last, Math.floor(range.to));
		index >= 0;
		index--
	) {
		const slot = itemAt(data, index);
		if (slot && "open" in slot) return index;
	}
	return -1;
}

export function getVisibleMinMax(
	data: SeriesItems<ChartCandleSlot>,
	range: IRange<number> | null,
): ChartMinMax | null {
	if (range === null) return null;
	const from = Math.max(0, Math.floor(range.from));
	const to = Math.min(itemCount(data) - 1, Math.ceil(range.to));
	let minMax: ChartMinMax | null = null;
	for (let index = from; index <= to; index++) {
		const candle = itemAt(data, index);
		if (!candle || !("low" in candle)) continue;
		const { high, low, time } = candle;
		minMax = {
			max:
				minMax === null || high > minMax.max.price
					? { price: high, time }
					: minMax.max,
			min:
				minMax === null || low < minMax.min.price
					? { price: low, time }
					: minMax.min,
		};
	}
	return minMax;
}

// The markers of the candles with the visible minimum and maximum prices
// marked on their candles, first so they stay next to the candles. One series
// stacks only the markers of one ascending list, so they are merged.
export function withMinMaxMarkers(
	markers: readonly ChartMarker[] | undefined,
	{ max, min }: ChartMinMax,
	options: ChartMinMaxMarkerOptions,
	fractionDigits: number,
): ChartMarker[] {
	return [
		{
			...options.max,
			text: formatNumber(max.price, fractionDigits),
			time: max.time,
		},
		{
			...options.min,
			text: formatNumber(min.price, fractionDigits),
			time: min.time,
		},
		...(markers ?? []),
	].sort((first, second) => first.time - second.time);
}

export function formatPrice(
	value: number,
	maximumFractionDigits?: number,
): string {
	return formatNumber(value, maximumFractionDigits);
}

export function formatOhlc(
	candle: Pick<PriceCandle, "open" | "high" | "low" | "close">,
): string {
	return `O ${formatPrice(candle.open)}  H ${formatPrice(candle.high)}  L ${formatPrice(candle.low)}  C ${formatPrice(candle.close)}`;
}

export function formatCandleRange(
	candle: Pick<PriceCandle, "open" | "high" | "low">,
): string {
	return formatRangePercent(((candle.high - candle.low) / candle.open) * 100);
}

// The open, high, low or close of the candle nearest to the price.
export function nearestCandlePrice(
	candle: Pick<PriceCandle, "open" | "high" | "low" | "close">,
	price: number,
): number {
	return [candle.high, candle.low, candle.close].reduce(
		(nearest, value) =>
			Math.abs(value - price) < Math.abs(nearest - price) ? value : nearest,
		candle.open,
	);
}

// The change from one price to another and the number of candles between
// them.
export function formatPriceMeasure(
	from: number,
	to: number,
	candles: number,
): string {
	const change = ((to - from) / from) * 100;
	const sign = displayedPercentSign(change, 2) > 0 ? "+" : "";
	return `${sign}${formatRangePercent(change, 2)} · ${candles} bars`;
}

export function isChartCandle(value: unknown): value is ChartCandle {
	return (
		typeof value === "object" &&
		value !== null &&
		"time" in value &&
		typeof value.time === "number" &&
		"open" in value &&
		"high" in value &&
		"low" in value &&
		"close" in value
	);
}

// The smallest non-zero magnitude of the prices of the candles.
function smallestPrice(slots: readonly ChartCandleSlot[]): number {
	return smallestMagnitude(
		slots.flatMap((slot) =>
			"open" in slot ? [slot.open, slot.high, slot.low, slot.close] : [],
		),
	);
}

export function valueResolution(values: Iterable<number>): ValueResolution {
	return resolutionOf(smallestMagnitude(values));
}

// The smallest non-zero magnitude of values, infinite without one.
function smallestMagnitude(values: Iterable<number>): number {
	let smallest = Number.POSITIVE_INFINITY;
	for (const value of values) {
		const magnitude = Math.abs(value);
		if (magnitude > 0 && magnitude < smallest) smallest = magnitude;
	}
	return smallest;
}

// The largest magnitude of values, zero without one.
function largestMagnitude(values: Iterable<number>): number {
	let largest = 0;
	for (const value of values) largest = Math.max(largest, Math.abs(value));
	return largest;
}

// Eight significant digits (at least cents) of the smallest non-zero magnitude,
// with a valid decimal tick base. Indicator panes use it too, so tiny values
// such as MACD of a low-priced coin keep their digits.
function resolutionOf(smallest: number): ValueResolution {
	const exponent = Number.isFinite(smallest)
		? Math.min(308, Math.max(2, 7 - Math.floor(Math.log10(smallest))))
		: 2;
	return {
		base: 10 ** exponent,
		// Intl accepts at most 100 fraction digits.
		fractionDigits: Math.min(100, exponent),
		minMove: 10 ** -exponent,
	};
}

// The axis price format of a resolution, short enough to fit the fixed axis
// width. Axis ticks carry floating-point noise near zero; rounding it at the
// resolution keeps it from widening the scale.
export function axisPriceFormat({
	base,
	fractionDigits,
	minMove,
}: ValueResolution): PriceFormatCustom {
	return {
		base,
		formatter: (value: number) => formatShortNumber(value, fractionDigits),
		minMove,
		type: "custom",
	};
}

export function formatChartTime(
	value: string | number,
	interval: CandleInterval,
): string {
	const timestamp =
		typeof value === "number" ? value * 1_000 : Date.parse(value);
	const date = new Date(timestamp);
	if (interval === CandleInterval["1h"]) {
		return `${hourTimeFormat.format(date)} UTC`;
	}
	if (interval === CandleInterval["1M"]) {
		return `${monthTimeFormat.format(date)} UTC`;
	}
	const day = dayTimeFormat.format(date);
	return interval === CandleInterval["1w"]
		? `Week of ${day} UTC`
		: `${day} UTC`;
}

export function nextCandleOpen(
	value: string,
	interval: CandleInterval,
): string {
	const date = new Date(value);
	switch (interval) {
		case CandleInterval["1h"]:
			date.setUTCHours(date.getUTCHours() + 1);
			break;
		case CandleInterval["1d"]:
			date.setUTCDate(date.getUTCDate() + 1);
			break;
		case CandleInterval["1w"]:
			date.setUTCDate(date.getUTCDate() + 7);
			break;
		case CandleInterval["1M"]:
			date.setUTCMonth(date.getUTCMonth() + 1);
			break;
	}
	return date.toISOString();
}

// Titles and values of the shapes with a title at one candle slot, by the panes
// the shapes are drawn in and then by their indicators, whose shapes come one
// after another: a line shows its value there in the color of its point,
// markers the value of the marker drawn on that candle.
export function createIndicatorLegend(
	{ candles, shapes }: Pick<ChartSeriesData, "candles" | "shapes">,
	slotIndex: number,
): ChartPaneLegend[] {
	const time = itemAt(candles, slotIndex)?.time;
	const legends = new Map<
		number,
		Pick<ChartPaneLegend, "owner" | "pane"> & {
			groups: { indicator: string; items: ChartLegendItem[] }[];
		}
	>();
	for (const shape of shapes) {
		if (shape.kind !== "line" && shape.kind !== "markers") continue;
		const item = legendItem(shape, slotIndex, time);
		const { id, indicator, pane } = shape;
		const legend = legends.get(pane);
		const last = legend?.groups.at(-1);
		if (last?.indicator === indicator) {
			last.items.push(item);
			continue;
		}
		const group = { indicator, items: [item] };
		if (legend) legend.groups.push(group);
		else legends.set(pane, { groups: [group], owner: id, pane });
	}
	return [...legends.values()];
}

export function legendText({
	title,
	value,
}: Pick<ChartLegendItem, "title" | "value">): string {
	return `${title} ${value ?? "—"}`;
}

function legendItem(
	shape: ChartLineShapeData | ChartMarkersShapeData,
	slotIndex: number,
	time: UTCTimestamp | undefined,
): ChartLegendItem {
	const { color, id, placement, title } = shape;
	const format = (value: number | undefined) =>
		value === undefined
			? null
			: placement === "overlay"
				? formatPrice(value)
				: formatNumber(value);
	if (shape.kind === "markers") {
		return {
			color,
			key: id,
			title,
			value: format(time === undefined ? undefined : shape.values.get(time)),
		};
	}
	const slot = itemAt(shape.data, slotIndex);
	return {
		color: (slot && "color" in slot ? slot.color : undefined) ?? color,
		key: id,
		title,
		value: format(slot && "value" in slot ? slot.value : undefined),
	};
}

// Fits a scale to the visible values while keeping its levels, such as RSI 30
// and 70, in view and staying within its bounds.
export function fitScaleToLevels(
	visible: AutoscaleInfo | null,
	{
		levels,
		max,
		min,
	}: Pick<ChartIndicatorScale, "max" | "min"> & {
		levels: readonly { value: number }[];
	},
): AutoscaleInfo | null {
	const values = levels.map(({ value }) => value);
	if (visible?.priceRange) {
		values.push(visible.priceRange.minValue, visible.priceRange.maxValue);
	}
	if (values.length === 0) return visible;
	return {
		...visible,
		priceRange: {
			maxValue: Math.min(Math.max(...values), max ?? Number.POSITIVE_INFINITY),
			minValue: Math.max(Math.min(...values), min ?? Number.NEGATIVE_INFINITY),
		},
	};
}

// Fits the pane to its visible values instead of the full range, such as RSI
// 0-100, so the line fills the pane without empty space above and below.
function paneScaleProvider(scale: ChartIndicatorScale): AutoscaleInfoProvider {
	return (baseImplementation) => fitScaleToLevels(baseImplementation(), scale);
}

// The label of an interval; an interval unknown to the frontend reads as is.
export function intervalLabel(interval: string): string {
	const known = chartIntervals.find((item) => item === interval);
	return known === undefined ? interval : candleIntervals[known].label;
}

// One value per candle interval.
export function intervalRecord<T>(
	value: (interval: CandleInterval) => T,
): Record<CandleInterval, T> {
	return Object.fromEntries(
		chartIntervals.map((interval) => [interval, value(interval)]),
	) as Record<CandleInterval, T>;
}
