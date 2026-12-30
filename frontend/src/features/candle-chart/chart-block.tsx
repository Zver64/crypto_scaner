import {
	Box,
	getDefaultZIndex,
	type MantineSpacing,
	RemoveScroll,
} from "@mantine/core";
import type { CSSProperties, ReactNode, Ref } from "react";

import { PageBlock } from "@/components/page-block";

interface ChartBlockProps {
	children: ReactNode;
	// The height of the block on the page while it covers the whole screen, null
	// while it is on the page.
	heldHeight: number | null;
	px: MantineSpacing;
	py: MantineSpacing;
	ref: Ref<HTMLElement>;
	style?: CSSProperties;
}

// Over the app header and under modals and notifications.
const fullScreenZIndex = getDefaultZIndex("app") + 1;

// The page block of the chart, which can cover the whole screen. It is laid
// over the page where it is in the tree: moved to another place, the chart
// would be created anew. An empty block keeps its place on the page.
export function ChartBlock({
	children,
	heldHeight,
	px,
	py,
	ref,
	style,
}: ChartBlockProps) {
	const fullScreen = heldHeight !== null;
	return (
		<>
			{fullScreen ? <Box h={heldHeight} /> : null}
			<RemoveScroll enabled={fullScreen} forwardProps ref={ref} removeScrollBar>
				<PageBlock
					component="section"
					px={px}
					py={py}
					radius={fullScreen ? 0 : undefined}
					style={
						fullScreen
							? {
									...style,
									inset: 0,
									position: "fixed",
									zIndex: fullScreenZIndex,
								}
							: style
					}
				>
					{children}
				</PageBlock>
			</RemoveScroll>
		</>
	);
}
