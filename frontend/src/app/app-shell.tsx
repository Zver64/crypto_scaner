import { AppShell, Group, Text } from "@mantine/core";
import { Outlet } from "@tanstack/react-router";

import { useGetCurrentUser, useGetReadiness } from "@/api/generated/api";
import { BackButton } from "@/app/back-button";
import { CloseSettingsButton } from "@/app/close-settings-button";
import { PageTitle } from "@/app/page-title";
import { SignIn } from "@/app/sign-in";
import type { ReadinessStatus } from "@/app/types";
import { UserMenu } from "@/app/user-menu";
import { pagePadding } from "@/components/page-block/constants";
import { headerContentHeight } from "@/components/page-viewport";
import { ShellContentCenter } from "@/components/shell-content-center";
import { FavoritesProvider } from "@/features/favorites/favorites-provider";
import { useSettingsOpen } from "@/features/settings/use-settings-open";
import { useCoinBack } from "@/routes/-use-coin-back";
import { telegramFrameColors } from "@/theme";
import { describeQueryError } from "@/utils/api-error";
import { BusinessRequestContext } from "@/utils/business-request-context";
import { getBusinessRequestPermission } from "@/utils/business-request-permission";
import { insideTelegram, useTelegramMiniApp } from "@/utils/telegram";

export function MiniAppShell() {
	useTelegramMiniApp(telegramFrameColors);
	const telegram = insideTelegram();
	// Retries ride out a slow first check. A later failed check only changes the
	// color of the header title: the backend has been ready once (data is kept on
	// refetch errors), so business requests stay allowed and screens stay mounted.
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
	const administrator = currentUser.data?.data.administrator;
	const settingsOpen = useSettingsOpen();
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
				px={{ base: "xs", sm: "sm" }}
				wrap="nowrap"
			>
				{/* Equal sides keep the title in the middle. */}
				<Group flex={1}>
					{coinBack ? <BackButton onBack={coinBack} /> : null}
					{administrator && settingsOpen ? <CloseSettingsButton /> : null}
				</Group>
				<PageTitle readiness={readinessStatus} />
				<Group flex={1} justify="flex-end">
					{permission.authenticated && administrator !== undefined ? (
						<UserMenu administrator={administrator} />
					) : null}
				</Group>
			</Group>
		</AppShell.Header>
	);

	return (
		<BusinessRequestContext value={permission}>
			<AppShell
				header={{ height: headerContentHeight }}
				padding={pagePadding}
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
