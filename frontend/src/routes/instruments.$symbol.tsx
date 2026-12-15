import { createFileRoute, useNavigate } from "@tanstack/react-router";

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

	return (
		<InstrumentAnalysisScreen
			// A new symbol builds the page anew, its calculator included.
			key={symbol}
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
