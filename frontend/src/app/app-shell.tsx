import { AppShell, Group, Text } from "@mantine/core";
import { Outlet } from "@tanstack/react-router";

import { useGetCurrentUser, useGetReadiness } from "@/api/generated/api";
import { AppName } from "@/app/app-name";
import { BackButton } from "@/app/back-button";
import { PageTitle } from "@/app/page-title";
import { ReadinessBadge } from "@/app/readiness-badge";
import { SignIn } from "@/app/sign-in";
import { SignOutButton } from "@/app/sign-out-button";
import type { ReadinessStatus } from "@/app/types";
import { paddedPageBreakpoint } from "@/components/page-block/constants";
import { headerContentHeight } from "@/components/page-viewport";
import { ShellContentCenter } from "@/components/shell-content-center";
import { FavoritesProvider } from "@/features/favorites/favorites-provider";
import { useCoinBack } from "@/routes/-use-coin-back";
import { telegramFrameColors } from "@/theme";
import { describeQueryError } from "@/utils/api-error";
import { getAppVersion } from "@/utils/app-version";
import { BusinessRequestContext } from "@/utils/business-request-context";
import { getBusinessRequestPermission } from "@/utils/business-request-permission";
import { insideTelegram, useTelegramMiniApp } from "@/utils/telegram";

export function MiniAppShell() {
	useTelegramMiniApp(telegramFrameColors);
	const telegram = insideTelegram();
	const appVersion = getAppVersion(import.meta.env.VITE_APP_VERSION);
	// Retries ride out a slow first check. A later failed check only changes the
	// badge: the backend has been ready once (data is kept on refetch errors),
	// so business requests stay allowed and screens stay mounted.
	const readiness = useGetReadiness({
		query: { refetchInterval: 30_000, retry: 3 },
	});
	const backendReady = readiness.data !== undefined;
	// Outside Telegram the current user tells whether the session cookie signs
	// the browser in; a 401 is final, so it is not retried.
	const currentUser = useGetCurrentUser({
		query: {
			enabled: backendReady,
			retry: (failureCount, error) => error.status !== 401 && failureCount < 3,
			staleTime: Number.POSITIVE_INFINITY,
		},
	});
	const permission = getBusinessRequestPermission({
		backendReady,
		insideTelegram: telegram,
		currentUserLoaded: currentUser.data !== undefined,
		currentUserErrorStatus: currentUser.error?.status,
	});
	const administrator = currentUser.data?.data.administrator === true;
	const coinBack = useCoinBack();
	const readinessStatus: ReadinessStatus = readiness.isPending
		? "checking"
		: readiness.isError
			? "unavailable"
			: "ready";

	const header = (
		<AppShell.Header>
			<Group
				h={headerContentHeight}
				justify="space-between"
				px={{ base: "xs", sm: "sm" }}
			>
				<Group gap="xs" wrap="nowrap">
					{coinBack ? <BackButton onBack={coinBack} /> : null}
					<AppName administrator={administrator} />
					<Text c="dimmed" size="xs">
						{appVersion}
					</Text>
				</Group>
				<PageTitle />
				<Group gap="xs">
					{!telegram && permission.authenticated ? <SignOutButton /> : null}
					<ReadinessBadge status={readinessStatus} />
				</Group>
			</Group>
		</AppShell.Header>
	);

	return (
		<BusinessRequestContext value={permission}>
			<AppShell
				header={{ height: headerContentHeight }}
				// A string zero: Mantine skips a falsy base padding and then offsets
				// the page by nothing, leaving it under the header.
				padding={{ base: "0", [paddedPageBreakpoint]: "sm" }}
				withBorder={false}
			>
				{permission.authenticated ? (
					// Around the header too: its coin switcher lists the favorites.
					<FavoritesProvider enabled={permission.allowed}>
						{header}
						<AppShell.Main>
							<Outlet />
						</AppShell.Main>
					</FavoritesProvider>
				) : (
					<>
						{header}
						<AppShell.Main>
							{permission.signInRequired ? (
								<SignIn />
							) : currentUser.isError ? (
								<ShellContentCenter>
									<Text>{describeQueryError(currentUser.error)}</Text>
								</ShellContentCenter>
							) : null}
						</AppShell.Main>
					</>
				)}
			</AppShell>
		</BusinessRequestContext>
	);
}
