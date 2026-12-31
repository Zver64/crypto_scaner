import { Group, Title, VisuallyHidden } from "@mantine/core";

import { PageBlock } from "@/components/page-block";
import { PageLink } from "@/features/navigation/page-link";

type Page = "coin-m" | "favorites" | "market-scan" | "top-coins";

interface PageNavigationProps {
	current: Page;
	title: string;
}

export function PageNavigation({ current, title }: PageNavigationProps) {
	return (
		<>
			<VisuallyHidden>
				<Title order={1}>{title}</Title>
			</VisuallyHidden>
			<PageBlock radius="sm" w="100%" withBorder>
				<Group aria-label="Pages" component="nav" gap={0} grow wrap="nowrap">
					<PageLink
						active={current === "favorites"}
						label="Favorites"
						to="/favorites"
					/>
					<PageLink
						active={current === "market-scan"}
						label="Scan"
						to="/scan"
						withDivider
					/>
					<PageLink
						active={current === "top-coins"}
						label="Top"
						to="/top-coins"
						withDivider
					/>
					<PageLink
						active={current === "coin-m"}
						label="COIN-M"
						to="/coin-m"
						withDivider
					/>
				</Group>
			</PageBlock>
		</>
	);
}
