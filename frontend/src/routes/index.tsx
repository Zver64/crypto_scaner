import { createFileRoute, redirect } from "@tanstack/react-router";

import { defaultVolatilitySettings } from "@/features/analysis/criteria";
import { parseLaunchSearch } from "@/routes/-launch-search";
import { parseMarketScanSearch } from "@/routes/-market-scan-search";
import { volatilitySettingsToSearch } from "@/routes/-volatility-settings-search";

// The home address only chooses the page to open, replacing itself in the
// history.
export const Route = createFileRoute("/")({
	validateSearch: (search) => ({
		...parseMarketScanSearch(search),
		...parseLaunchSearch(search),
	}),
	beforeLoad: ({ search }) => {
		// A coin link from a bot message opens the Mini App here; it shows the
		// coin with the default volatility settings, replacing the launch URL, so a
		// reload stays on the page shown then.
		if (search.tgWebAppStartParam) {
			throw redirect({
				to: "/instruments/$symbol",
				params: { symbol: search.tgWebAppStartParam },
				search: volatilitySettingsToSearch(defaultVolatilitySettings),
				replace: true,
			});
		}
		// The Market Scan used to live here, so links with its search open it.
		const scanSearch = parseMarketScanSearch({ ...search });
		if (Object.keys(scanSearch).length > 0) {
			throw redirect({ to: "/scan", search: scanSearch, replace: true });
		}
		// The search keeps the error of a failed browser sign-in, and the hash
		// keeps the Telegram launch data.
		throw redirect({
			to: "/favorites",
			search: (previous) => ({
				...previous,
				...volatilitySettingsToSearch(defaultVolatilitySettings),
			}),
			hash: true,
			replace: true,
		});
	},
});
