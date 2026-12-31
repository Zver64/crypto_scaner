import type { ReactNode } from "react";

import type { CandleInterval } from "@/api/generated/models";
import { PriceHistoryChart } from "@/features/candle-chart";
import type { ChartDrawings } from "@/features/candle-chart/drawings/types";
import type { CoinChartData } from "@/features/instrument-analysis/coin-chart-data";
import { CoinChartPlaceholder } from "@/features/instrument-analysis/coin-chart-placeholder";

interface CoinChartProps {
	// More buttons after the interval switch.
	actions?: ReactNode;
	drawings: ChartDrawings;
	drawingsEditable: boolean;
	failed: boolean;
	fillHeight: boolean;
	interval: CandleInterval;
	onIntervalChange(interval: CandleInterval): void;
	priceLevels?: readonly number[];
	// The backend indicator catalogs of every interval have loaded.
	ready: boolean;
	source: CoinChartData;
	symbol: string;
}

// The live chart waits for the backend indicator catalogs of every interval,
// which define the indicators and panes it draws.
export function CoinChart({
	actions,
	drawings,
	drawingsEditable,
	failed,
	fillHeight,
	interval,
	onIntervalChange,
	priceLevels,
	ready,
	source,
	symbol,
}: CoinChartProps) {
	if (!ready) {
		return <CoinChartPlaceholder failed={failed} />;
	}
	return (
		<PriceHistoryChart
			actions={actions}
			comparison={source.comparison}
			drawings={drawings}
			drawingsEditable={drawingsEditable}
			fillHeight={fillHeight}
			interval={interval}
			key={symbol}
			onIntervalChange={onIntervalChange}
			priceLevels={priceLevels}
			source={source}
			symbol={symbol}
		/>
	);
}
