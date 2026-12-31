import { BlockStack } from "@/components/block-stack";
import {
	paddedPageBreakpoint,
	pageGap,
} from "@/components/page-block/constants";
import type { CoinPageLayoutProps } from "@/features/instrument-analysis/types";

// Every block in one column, the settings above the chart.
export function CoinPageNarrowLayout({
	alerts,
	calculator,
	chart,
	settingsForm,
}: CoinPageLayoutProps) {
	return (
		<BlockStack
			// Without page padding the first block would touch the app header.
			pt={{ base: pageGap.base, [paddedPageBreakpoint]: 0 }}
		>
			{settingsForm}
			{chart}
			{calculator}
			{alerts}
		</BlockStack>
	);
}
