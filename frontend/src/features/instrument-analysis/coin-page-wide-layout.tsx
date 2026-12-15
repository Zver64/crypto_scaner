import { Stack } from "@mantine/core";

import { SidebarLayout } from "@/components/sidebar-layout";
import type { CoinPageLayoutProps } from "@/features/instrument-analysis/types";

// The chart beside a sidebar of the other blocks, taking the free height.
export function CoinPageWideLayout({
	alerts,
	back,
	calculator,
	chart,
	gap,
	settingsForm,
}: CoinPageLayoutProps) {
	return (
		<SidebarLayout
			gap={gap}
			sidebar={
				<Stack gap={gap}>
					{settingsForm}
					{calculator}
					{alerts}
				</Stack>
			}
			sidebarPosition="end"
		>
			<Stack flex={1} gap={gap}>
				{back}
				{chart}
			</Stack>
		</SidebarLayout>
	);
}
