import { Stack } from "@mantine/core";

import type { CoinPageLayoutProps } from "@/features/instrument-analysis/types";

// Every block in one column, the settings above the chart.
export function CoinPageNarrowLayout({
	alerts,
	back,
	calculator,
	chart,
	gap,
	settingsForm,
}: CoinPageLayoutProps) {
	return (
		<Stack gap={gap}>
			{back}
			{settingsForm}
			{chart}
			{calculator}
			{alerts}
		</Stack>
	);
}
