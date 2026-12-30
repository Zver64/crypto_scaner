import type {
	ScreenBox,
	ScreenLine,
	ScreenPoint,
	ScreenSize,
} from "@/features/candle-chart/drawings/types";

export function distanceToPoint(point: ScreenPoint, to: ScreenPoint): number {
	return Math.hypot(point.x - to.x, point.y - to.y);
}

export function distanceToLine(
	point: ScreenPoint,
	{ from, to }: ScreenLine,
): number {
	const dx = to.x - from.x;
	const dy = to.y - from.y;
	const squaredLength = dx * dx + dy * dy;
	if (squaredLength === 0) return distanceToPoint(point, from);
	const along =
		((point.x - from.x) * dx + (point.y - from.y) * dy) / squaredLength;
	const share = clamp(along, 0, 1);
	return distanceToPoint(point, {
		x: from.x + share * dx,
		y: from.y + share * dy,
	});
}

export function insidePolygon(
	{ x, y }: ScreenPoint,
	outline: readonly ScreenPoint[],
): boolean {
	let inside = false;
	let previous = outline.at(-1);
	for (const corner of outline) {
		if (
			previous !== undefined &&
			corner.y > y !== previous.y > y &&
			x <
				corner.x +
					((y - corner.y) / (previous.y - corner.y)) * (previous.x - corner.x)
		) {
			inside = !inside;
		}
		previous = corner;
	}
	return inside;
}

// The line from a point through another one to the edge of the pane, and at
// least to the other point.
export function rayLine(
	from: ScreenPoint,
	through: ScreenPoint,
	pane: ScreenSize,
): ScreenLine {
	const dx = through.x - from.x;
	const dy = through.y - from.y;
	const length = Math.min(
		lengthToEdge(from.x, dx, pane.width),
		lengthToEdge(from.y, dy, pane.height),
	);
	if (!Number.isFinite(length)) return { from, to: through };
	const share = Math.max(1, length);
	return { from, to: { x: from.x + share * dx, y: from.y + share * dy } };
}

function lengthToEdge(start: number, step: number, size: number): number {
	if (step === 0) return Number.POSITIVE_INFINITY;
	return ((step > 0 ? size : 0) - start) / step;
}

// The part of a line inside the pane, or null when it does not cross it.
export function clipLine(
	{ from, to }: ScreenLine,
	pane: ScreenSize,
): ScreenLine | null {
	const dx = to.x - from.x;
	const dy = to.y - from.y;
	let start = 0;
	let end = 1;
	// How far the start is inside each edge, and the step towards that edge.
	for (const [inside, step] of [
		[from.x, -dx],
		[pane.width - from.x, dx],
		[from.y, -dy],
		[pane.height - from.y, dy],
	] as const) {
		if (step === 0) {
			if (inside < 0) return null;
		} else if (step < 0) {
			start = Math.max(start, inside / step);
		} else {
			end = Math.min(end, inside / step);
		}
	}
	if (start > end) return null;
	const at = (share: number) => ({
		x: from.x + share * dx,
		y: from.y + share * dy,
	});
	return { from: at(start), to: at(end) };
}

// The part of a filled area inside the pane.
export function clipPolygon(
	outline: readonly ScreenPoint[],
	pane: ScreenSize,
): ScreenPoint[] {
	// How far a point is inside each edge.
	const edges = [
		({ x }: ScreenPoint) => x,
		({ x }: ScreenPoint) => pane.width - x,
		({ y }: ScreenPoint) => y,
		({ y }: ScreenPoint) => pane.height - y,
	];
	return edges.reduce<ScreenPoint[]>(
		(corners, inside) =>
			corners.flatMap((corner, index) => {
				const previous = corners.at(index - 1) ?? corner;
				const before = inside(previous);
				const now = inside(corner);
				const share = before / (before - now);
				const crossing =
					before < 0 === now < 0
						? []
						: [
								{
									x: previous.x + share * (corner.x - previous.x),
									y: previous.y + share * (corner.y - previous.y),
								},
							];
				return now < 0 ? crossing : [...crossing, corner];
			}),
		[...outline],
	);
}

// The box around what the pane shows of the lines and the area between them,
// or null when it shows nothing.
export function visibleBox(
	lines: readonly ScreenLine[],
	area: readonly ScreenPoint[] | null,
	pane: ScreenSize,
): ScreenBox | null {
	const points = lines.flatMap((line) => {
		const visible = clipLine(line, pane);
		return visible ? [visible.from, visible.to] : [];
	});
	if (points.length === 0) {
		// Without a line across it, the pane is all inside the area or outside.
		const center = { x: pane.width / 2, y: pane.height / 2 };
		return area !== null && insidePolygon(center, area)
			? { ...pane, left: 0, top: 0 }
			: null;
	}
	const xs = points.map(({ x }) => x);
	const ys = points.map(({ y }) => y);
	const left = Math.min(...xs);
	const top = Math.min(...ys);
	return {
		height: Math.max(...ys) - top,
		left,
		top,
		width: Math.max(...xs) - left,
	};
}

export function insidePane({ x, y }: ScreenPoint, pane: ScreenSize): boolean {
	return x >= 0 && x < pane.width && y >= 0 && y < pane.height;
}

export function clampToPane(
	{ x, y }: ScreenPoint,
	pane: ScreenSize,
): ScreenPoint {
	return { x: clamp(x, 0, pane.width - 1), y: clamp(y, 0, pane.height - 1) };
}

// Above the box, or under it without room above, inside the pane.
export function panelPosition(
	box: ScreenBox,
	pane: ScreenBox,
	panel: ScreenSize,
	gap: number,
): { left: number; top: number } {
	const above = box.top - gap - panel.height;
	const below = box.top + box.height + gap;
	const lastTop = pane.top + pane.height - panel.height;
	return {
		left: clamp(
			box.left + (box.width - panel.width) / 2,
			pane.left,
			pane.left + pane.width - panel.width,
		),
		top: clamp(
			above >= pane.top || below > lastTop ? above : below,
			pane.top,
			lastTop,
		),
	};
}

// The lower bound wins when the bounds cross.
function clamp(value: number, min: number, max: number): number {
	return Math.max(min, Math.min(value, max));
}
