import { Flex, type MantineColor, Text } from "@mantine/core";
import { useMatch, useMatches } from "@tanstack/react-router";

import { AppName } from "@/app/app-name";
import { CoinSwitcher } from "@/app/coin-switcher";
import type { ReadinessStatus } from "@/app/types";
import { useBusinessRequestPermission } from "@/utils/business-request-context";

const readinessColors = {
	checking: "yellow",
	ready: undefined,
	unavailable: "red",
} as const satisfies Record<ReadinessStatus, MantineColor | undefined>;

interface PageTitleProps {
	readiness: ReadinessStatus;
}

// The title in the header, whose color shows the backend readiness. On the coin
// page it is the coin name, which opens the favorites of a signed-in user. On
// pages without a title and on the sign-in screen it is the app name.
export function PageTitle({ readiness }: PageTitleProps) {
	const { authenticated, signInRequired } = useBusinessRequestPermission();
	const pageTitle = useMatches({
		select: (matches) => matches.at(-1)?.context.pageTitle,
	});
	const coinSearch = useMatch({
		from: "/instruments/$symbol",
		select: (match) => match.search,
		shouldThrow: false,
	});
	return (
		<Flex c={readinessColors[readiness]} miw={0}>
			{!pageTitle || signInRequired ? (
				<AppName />
			) : coinSearch && authenticated ? (
				<CoinSwitcher search={coinSearch} symbol={pageTitle} />
			) : (
				<Text fw={700} truncate>
					{pageTitle}
				</Text>
			)}
		</Flex>
	);
}
