import { Title, VisuallyHidden } from "@mantine/core";
import { useNavigate } from "@tanstack/react-router";

import { PageTabs } from "@/components/page-tabs";

const pages = [
	{ label: "Favorites", value: "/favorites" },
	{ label: "Scan", value: "/scan" },
	{ label: "Top", value: "/top-coins" },
	{ label: "COIN-M", value: "/coin-m" },
] as const;

export interface PageNavigationProps {
	current: (typeof pages)[number]["value"];
	title: string;
}

// The switch between the main pages.
export function PageNavigation({ current, title }: PageNavigationProps) {
	const navigate = useNavigate();
	return (
		<>
			<VisuallyHidden>
				<Title order={1}>{title}</Title>
			</VisuallyHidden>
			<PageTabs
				items={pages}
				onChange={(to) => void navigate({ to })}
				value={current}
			/>
		</>
	);
}
