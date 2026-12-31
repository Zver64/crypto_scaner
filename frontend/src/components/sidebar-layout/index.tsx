import { Flex } from "@mantine/core";
import type { ReactNode } from "react";

import { BlockStack } from "@/components/block-stack";
import { pageGap } from "@/components/page-block/constants";
import { usePageViewport } from "@/components/page-viewport";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";

const sidebarWidth = 380;
const scrollStyle = { overflowY: "auto" } as const;

interface SidebarLayoutProps {
	children: ReactNode;
	sidebar: ReactNode;
	sidebarPosition: "end" | "start";
}

// One column on smaller screens, with the sidebar before or after the main
// content. On wide screens the sidebar sits beside the content at a fixed
// width, the layout fits the page viewport, or the free height of a flex column
// parent, and the sidebar and the content scroll on their own. Blocks of both
// follow each other with the page gap.
export function SidebarLayout({
	children,
	sidebar,
	sidebarPosition,
}: SidebarLayoutProps) {
	const viewport = usePageViewport();
	const wide = useWideLayout();
	const aside = (
		<BlockStack
			flex={wide ? "none" : undefined}
			style={wide ? scrollStyle : undefined}
			w={wide ? sidebarWidth : "100%"}
		>
			{sidebar}
		</BlockStack>
	);
	return (
		<Flex
			direction={wide ? "row" : "column"}
			gap={pageGap}
			h={wide ? viewport.height : undefined}
			// In a flex column parent the free height wins over the page height.
			style={wide ? { flex: 1, minHeight: 0 } : undefined}
		>
			{sidebarPosition === "start" ? aside : null}
			<BlockStack
				flex={wide ? 1 : undefined}
				miw={0}
				style={wide ? scrollStyle : undefined}
			>
				{children}
			</BlockStack>
			{sidebarPosition === "end" ? aside : null}
		</Flex>
	);
}
