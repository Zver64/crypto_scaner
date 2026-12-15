import {
	useCanGoBack,
	useMatch,
	useNavigate,
	useRouter,
} from "@tanstack/react-router";

import { defaultMarketScanCriteria } from "@/features/market-scan/pipeline";
import { scanCriteriaToSearch } from "@/routes/-scan-criteria-search";
import { volatilitySettingsFromSearch } from "@/routes/-volatility-settings-search";

// Leaves the open coin page; null on other pages. A coin opened directly (a
// link or a reload) has no page to go back to, so it returns to the Market
// Scan with its volatility settings and the default filters.
export function useCoinBack(): (() => void) | null {
	const search = useMatch({
		from: "/instruments/$symbol",
		select: (match) => match.search,
		shouldThrow: false,
	});
	const router = useRouter();
	const navigate = useNavigate();
	const canGoBack = useCanGoBack();
	if (!search) return null;
	return () => {
		if (canGoBack) {
			router.history.back();
		} else {
			void navigate({
				to: "/",
				search: scanCriteriaToSearch({
					...defaultMarketScanCriteria,
					...volatilitySettingsFromSearch(search),
				}),
			});
		}
	};
}
