import { Flex } from "@mantine/core";
import type { ReactNode } from "react";

import { pagePadding } from "@/components/page-block/constants";
import { usePageViewport } from "@/components/page-viewport";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";

interface PageStackProps {
	children: ReactNode;
}

// A page column that fits the viewport on wide screens, so a sidebar layout
// below fixed blocks such as the page navigation fills the remaining height
// instead of making the page scroll. The gap equals the page padding, so the
// navigation has the same space above and below.
export function PageStack({ children }: PageStackProps) {
	const viewport = usePageViewport();
	const wide = useWideLayout();
	return (
		<Flex
			direction="column"
			gap={pagePadding}
			h={wide ? viewport.height : undefined}
		>
			{children}
		</Flex>
	);
}
