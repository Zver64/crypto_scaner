import { Stack } from "@mantine/core";

import { paddedPageBreakpoint } from "@/components/page-block/constants";
import type { CoinPageLayoutProps } from "@/features/instrument-analysis/types";

// Every block in one column, the settings above the chart.
export function CoinPageNarrowLayout({
	alerts,
	calculator,
	chart,
	gap,
	settingsForm,
}: CoinPageLayoutProps) {
	return (
		<Stack
			gap={gap}
			// Without page padding the first block would touch the app header.
			pt={{ base: gap, [paddedPageBreakpoint]: 0 }}
		>
			{settingsForm}
			{chart}
			{calculator}
			{alerts}
		</Stack>
	);
}
