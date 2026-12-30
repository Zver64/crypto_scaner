import type {
	Candle,
	CandleInterval,
	ChartPageResponse,
	ChartShape,
} from "@/api/generated/models";
import { validateCandles } from "@/features/instrument-analysis/candle-page";
import { unexpectedApiError } from "@/utils/api-error";

export function validateChartPage(
	page: ChartPageResponse,
	expectedSymbol: string,
	expectedInterval: CandleInterval,
): ChartPageResponse {
	if (
		page.symbol !== expectedSymbol.toUpperCase() ||
		page.interval !== expectedInterval ||
		(page.has_more && !page.next_before) ||
		(!page.has_more && page.next_before)
	) {
		throw unexpectedApiError();
	}
	validateCandles(page.candles);
	if (
		page.next_before &&
		(!Number.isFinite(Date.parse(page.next_before)) ||
			page.candles.length === 0 ||
			page.next_before !== page.candles[0]?.open_time)
	) {
		throw unexpectedApiError();
	}
	validateShapes(page);
	return page;
}

// Shapes have distinct ids, lie in panes the page has, and lie on its
// candles. Scale bounds only shape the pane and are not a data constraint.
function validateShapes({ candles, panes, shapes }: ChartPageResponse) {
	const paneKeys = new Set(panes.map(({ key }) => key));
	if (
		paneKeys.size !== panes.length ||
		new Set(shapes.map(({ id }) => id)).size !== shapes.length
	) {
		throw unexpectedApiError();
	}
	for (const shape of shapes) {
		const inPane = shape.pane !== undefined && paneKeys.has(shape.pane);
		if (
			(shape.placement === "pane") !== inPane ||
			(shape.placement !== "pane" && shape.pane !== undefined)
		) {
			throw unexpectedApiError();
		}
	}
	validateShapeTimes(shapes, openTimes(candles));
}

// Line and area points lie on the candles they arrive with and follow each
// other in time; markers and segments may also lie on earlier candles.
function validateShapeTimes(
	shapes: readonly ChartShape[],
	candleTimes: ReadonlySet<number>,
	earlierTimes?: ReadonlySet<number>,
) {
	for (const shape of shapes) {
		const times = shapeTimes(shape).map((time) => Date.parse(time));
		const isLine = shape.kind === "line" || shape.kind === "area";
		if (
			times.some(
				(time, index) =>
					!(candleTimes.has(time) || (!isLine && earlierTimes?.has(time))) ||
					(isLine && index > 0 && time <= (times[index - 1] ?? 0)),
			)
		) {
			throw unexpectedApiError();
		}
	}
}

function openTimes(candles: readonly Candle[]): Set<number> {
	return new Set(candles.map((candle) => Date.parse(candle.open_time)));
}

// The candle times a shape lies on.
function shapeTimes(shape: ChartShape): string[] {
	switch (shape.kind) {
		case "line":
		case "area":
			return shape.points.map(({ time }) => time);
		case "markers":
			return shape.points.flatMap(({ calculated_time, time }) => [
				time,
				calculated_time,
			]);
		case "segments":
			return shape.segments.flatMap(({ calculated_time, from, to }) => [
				from.time,
				to.time,
				calculated_time,
			]);
	}
	return [];
}

// A live chart in two parts: the snapshot before its last candle, which stays
// the same object until the next snapshot, and the end from that candle on,
// which updates replace.
export interface LiveChart {
	history: ChartPageResponse;
	historyTimes: ReadonlySet<number>;
	end: LiveChartEnd;
}

type LiveChartEnd = Pick<ChartPageResponse, "candles" | "shapes">;

// Splits a validated snapshot.
export function createLiveChart(page: ChartPageResponse): LiveChart {
	const last = page.candles.at(-1);
	const since = last ? Date.parse(last.open_time) : Number.POSITIVE_INFINITY;
	const history = { ...page, ...filterChart(page, (time) => time < since) };
	return {
		end: filterChart(page, (time) => time >= since),
		history,
		historyTimes: openTimes(history.candles),
	};
}

// Replaces the current candle and, of every shape, what was calculated from
// it on; what closed candles calculated stays. Only the end is merged and
// validated.
export function applyChartTail(
	chart: LiveChart,
	tail: ChartPageResponse,
): LiveChart {
	const from = tail.candles[0]?.open_time;
	if (!from || tail.shapes.length !== chart.end.shapes.length)
		throw unexpectedApiError();
	const since = Date.parse(from);
	const closed = filterChart(chart.end, (time) => time < since);
	if (closed.candles.length < chart.end.candles.length - 1)
		throw unexpectedApiError();
	const updates = new Map(tail.shapes.map((shape) => [shape.id, shape]));
	const end: LiveChartEnd = {
		candles: [...closed.candles, ...tail.candles],
		shapes: closed.shapes.map((shape) =>
			appendShape(shape, updates.get(shape.id)),
		),
	};
	// The end follows the last candle of the history.
	validateCandles([...chart.history.candles.slice(-1), ...end.candles]);
	validateShapeTimes(end.shapes, openTimes(end.candles), chart.historyTimes);
	return { ...chart, end };
}

// The candles opened, and what of the shapes candles opened, at the wanted
// times calculated.
function filterChart(
	{ candles, shapes }: LiveChartEnd,
	wanted: (time: number) => boolean,
): LiveChartEnd {
	const keep = <T>(items: readonly T[], time: (item: T) => string) =>
		items.filter((item) => wanted(Date.parse(time(item))));
	return {
		candles: keep(candles, (candle) => candle.open_time),
		shapes: shapes.map((shape): ChartShape => {
			switch (shape.kind) {
				case "line":
					return { ...shape, points: keep(shape.points, ({ time }) => time) };
				case "area":
					return { ...shape, points: keep(shape.points, ({ time }) => time) };
				case "markers":
					return {
						...shape,
						points: keep(shape.points, (marker) => marker.calculated_time),
					};
				case "segments":
					return {
						...shape,
						segments: keep(
							shape.segments,
							(segment) => segment.calculated_time,
						),
					};
			}
			return shape;
		}),
	};
}

function appendShape(
	shape: ChartShape,
	update: ChartShape | undefined,
): ChartShape {
	if (shape.kind === "line" && update?.kind === "line") {
		return { ...shape, points: [...shape.points, ...update.points] };
	}
	if (shape.kind === "area" && update?.kind === "area") {
		return { ...shape, points: [...shape.points, ...update.points] };
	}
	if (shape.kind === "markers" && update?.kind === "markers") {
		return { ...shape, points: [...shape.points, ...update.points] };
	}
	if (shape.kind === "segments" && update?.kind === "segments") {
		return { ...shape, segments: [...shape.segments, ...update.segments] };
	}
	throw unexpectedApiError();
}
