import { Text } from "@mantine/core";
import { useMatch, useMatches } from "@tanstack/react-router";

import { CoinSwitcher } from "@/app/coin-switcher";
import { useBusinessRequestPermission } from "@/utils/business-request-context";

// The page title in the header. On the coin page it is the coin name, which
// opens the favorites of a signed-in user.
export function PageTitle() {
	const { authenticated } = useBusinessRequestPermission();
	const pageTitle = useMatches({
		select: (matches) => matches.at(-1)?.context.pageTitle,
	});
	const coinSearch = useMatch({
		from: "/instruments/$symbol",
		select: (match) => match.search,
		shouldThrow: false,
	});
	if (!pageTitle) return null;
	if (coinSearch && authenticated) {
		return <CoinSwitcher search={coinSearch} symbol={pageTitle} />;
	}
	return (
		<Text fw={700} truncate>
			{pageTitle}
		</Text>
	);
}
