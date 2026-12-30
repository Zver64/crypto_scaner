import type {
	DeepPartial,
	IRange,
	Time,
	TimeChartOptions,
} from "lightweight-charts";
import type { CSSProperties, ReactNode } from "react";

export interface ChartCanvasHandle {
	generation(): number;
	containerWidth(): number;
	fitContent(): void;
	getVisibleLogicalRange(): IRange<number> | null;
	setVisibleLogicalRange(range: IRange<number>): void;
}

export interface ChartCanvasProps {
	"aria-label"?: string;
	children: ReactNode;
	className?: string;
	// Whether a double click just made must not reset the heights of the panes,
	// such as two clicks of a drawing tool.
	keepsPaneHeights?(): boolean;
	onVisibleLogicalRangeChange?(range: IRange<number> | null): void;
	options: DeepPartial<TimeChartOptions>;
	paneStretchFactors?: readonly number[];
	role?: string;
	style?: CSSProperties;
}

// Items of a series in time order, in two parts: the history, which keeps its
// reference while only the newest items change, and the end that follows it.
// A live tick replaces only the end, so the history is neither copied nor
// walked again.
export interface SeriesItems<T> {
	history: readonly T[];
	end: readonly T[];
}

export interface ItemUpdate<T> {
	item: T;
	// The series has items after this one.
	historical: boolean;
}

// A point of a series fill: the area between value and base, or a gap.
export type SeriesFillPoint =
	| { time: Time }
	| { time: Time; value: number; base: number; color: string };
