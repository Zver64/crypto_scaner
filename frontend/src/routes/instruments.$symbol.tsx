import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import { defaultChartInterval } from "@/features/candle-chart/intervals";
import { InstrumentAnalysisScreen } from "@/features/instrument-analysis/instrument-analysis-screen";
import {
	parseVolatilitySettingsOnlySearch,
	volatilitySettingsFromSearch,
	volatilitySettingsToSearch,
} from "@/routes/-volatility-settings-search";

export const Route = createFileRoute("/instruments/$symbol")({
	component: InstrumentRoute,
	validateSearch: parseVolatilitySettingsOnlySearch,
	beforeLoad: ({ params }) => ({ pageTitle: params.symbol.toUpperCase() }),
});

function InstrumentRoute() {
	const { symbol } = Route.useParams();
	const settings = volatilitySettingsFromSearch(Route.useSearch());
	const navigate = useNavigate({ from: Route.fullPath });
	// The route stays mounted when only the symbol changes, so the next coin
	// opens with the same interval.
	const [chartInterval, setChartInterval] = useState(defaultChartInterval);

	return (
		<InstrumentAnalysisScreen
			chartInterval={chartInterval}
			// A new symbol builds the page anew, its calculator included.
			key={symbol}
			onChartIntervalChange={setChartInterval}
			// The settings live only in the URL; applying them keeps the scroll.
			onSettingsCommit={(nextSettings) => {
				void navigate({
					search: volatilitySettingsToSearch(nextSettings),
					replace: true,
					resetScroll: false,
				});
			}}
			settings={settings}
			symbol={symbol}
		/>
	);
}
