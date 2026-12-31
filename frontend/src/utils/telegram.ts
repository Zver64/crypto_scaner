import { useEffect, useEffectEvent } from "react";

interface TelegramBackButton {
	hide(): void;
	offClick(listener: () => void): void;
	onClick(listener: () => void): void;
	show(): void;
}

interface TelegramWebApp {
	BackButton?: TelegramBackButton;
	disableVerticalSwipes?(): void;
	expand(): void;
	initData: string;
	isVersionAtLeast?(version: string): boolean;
	openLink?(url: string): void;
	ready(): void;
	setBackgroundColor?(color: string): void;
	setBottomBarColor?(color: string): void;
	setHeaderColor?(color: string): void;
}

/** Colors of the Telegram frame around the app, as `#RRGGBB`. */
interface TelegramFrameColors {
	background: string;
	bottomBar: string;
	header: string;
}

declare global {
	interface Window {
		Telegram?: { WebApp?: TelegramWebApp };
	}
}

const initializedWebApps = new WeakSet<TelegramWebApp>();

export function initializeTelegramMiniApp(
	webApp: TelegramWebApp,
	frameColors: TelegramFrameColors,
) {
	if (initializedWebApps.has(webApp)) {
		return;
	}

	webApp.ready();
	webApp.expand();
	if (webApp.isVersionAtLeast?.("6.1")) {
		webApp.setBackgroundColor?.(frameColors.background);
	}
	// Versions 6.1 to 6.8 accept only the colors of the Telegram theme here.
	if (webApp.isVersionAtLeast?.("6.9")) {
		webApp.setHeaderColor?.(frameColors.header);
	}
	if (webApp.isVersionAtLeast?.("7.7")) {
		webApp.disableVerticalSwipes?.();
	}
	if (webApp.isVersionAtLeast?.("7.10")) {
		webApp.setBottomBarColor?.(frameColors.bottomBar);
	}
	initializedWebApps.add(webApp);
}

export function useTelegramMiniApp(frameColors: TelegramFrameColors) {
	const webApp = window.Telegram?.WebApp;

	useEffect(() => {
		if (webApp) {
			initializeTelegramMiniApp(webApp, frameColors);
		}
	}, [webApp, frameColors]);

	return { webApp };
}

export function getTelegramInitData() {
	if (typeof window === "undefined") return undefined;
	return window.Telegram?.WebApp?.initData;
}

/**
 * Whether the app runs as a Telegram Mini App, which signs in with its init
 * data and a Bearer session token. In a browser the session is a cookie.
 */
export function insideTelegram(): boolean {
	return Boolean(getTelegramInitData()?.trim());
}

/** Telegram user ID that init data claims; the backend verifies it. */
export function telegramUserID(
	initData = getTelegramInitData(),
): number | undefined {
	if (!initData) return undefined;
	try {
		const rawUser = new URLSearchParams(initData).get("user");
		if (!rawUser) return undefined;
		const user = JSON.parse(rawUser) as { id?: unknown };
		return typeof user.id === "number" && Number.isSafeInteger(user.id)
			? user.id
			: undefined;
	} catch {
		return undefined;
	}
}

export function openTelegramExternalLink(url: string): boolean {
	if (typeof window === "undefined") {
		return false;
	}

	const openLink = window.Telegram?.WebApp?.openLink;
	if (!openLink) {
		return false;
	}

	openLink(url);
	return true;
}

function telegramBackButton() {
	const webApp = window.Telegram?.WebApp;
	return webApp?.BackButton && (webApp.isVersionAtLeast?.("6.1") ?? true)
		? webApp.BackButton
		: undefined;
}

export function useTelegramBackButton(onBack: () => void) {
	const backButton = telegramBackButton();
	const onBackEvent = useEffectEvent(onBack);

	useEffect(() => {
		if (!backButton) {
			return;
		}

		const handleClick = () => onBackEvent();
		backButton.onClick(handleClick);
		backButton.show();

		return () => {
			backButton.offClick(handleClick);
			backButton.hide();
		};
	}, [backButton]);

	return backButton !== undefined;
}
