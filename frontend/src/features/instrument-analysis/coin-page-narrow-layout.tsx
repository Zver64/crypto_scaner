import { Stack } from "@mantine/core";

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
		<Stack gap={gap}>
			{settingsForm}
			{chart}
			{calculator}
			{alerts}
		</Stack>
	);
}
