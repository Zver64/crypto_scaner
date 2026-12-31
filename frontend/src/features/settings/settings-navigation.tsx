import { useLocation, useNavigate } from "@tanstack/react-router";

import { PageTabs } from "@/components/page-tabs";

const pages = [
	{ label: "Indicators", value: "/admin" },
	{ label: "Signals", value: "/admin/signals" },
	{ label: "Strategies", value: "/admin/strategies" },
	{ label: "Backtest", value: "/admin/backtest" },
	{ label: "Users", value: "/admin/users" },
	{ label: "Tokens", value: "/admin/tokens" },
	{ label: "Commands", value: "/admin/commands" },
] as const;

type SettingsPage = (typeof pages)[number]["value"];

// The switch between the administrator settings pages.
export function SettingsNavigation() {
	// The pathname, unlike the stable useMatchRoute callback, changes on
	// navigation, so React Compiler recomputes the current page.
	const pathname = useLocation({ select: (location) => location.pathname });
	const navigate = useNavigate();
	const current: SettingsPage =
		pages.find(
			({ value }) =>
				value !== "/admin" &&
				(pathname === value || pathname.startsWith(`${value}/`)),
		)?.value ?? "/admin";
	return (
		<PageTabs
			items={pages}
			// Replacing keeps a single history entry, so closing the settings
			// returns to the page they were opened from.
			onChange={(to) => void navigate({ replace: true, to })}
			value={current}
		/>
	);
}
