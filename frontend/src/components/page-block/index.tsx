import {
	Paper,
	type PaperProps,
	polymorphic,
	useMantineTheme,
	useMatches,
} from "@mantine/core";

import { paddedPageBreakpoint } from "@/components/page-block/constants";

function PageBlockRoot({ radius, ...others }: PaperProps) {
	const { defaultRadius } = useMantineTheme();
	const blockRadius = useMatches(
		{ base: 0, [paddedPageBreakpoint]: radius ?? defaultRadius },
		{ getInitialValueInEffect: false },
	);
	return <Paper radius={blockRadius} {...others} />;
}

// A Paper placed on the page. On phones the page has no padding, so the block
// reaches the screen edges with square corners; `radius` applies from the
// padded page breakpoint up.
export const PageBlock = polymorphic<"div", PaperProps>(PageBlockRoot);
