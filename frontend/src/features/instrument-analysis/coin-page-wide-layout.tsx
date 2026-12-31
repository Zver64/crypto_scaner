import { SidebarLayout } from "@/components/sidebar-layout";
import type { CoinPageLayoutProps } from "@/features/instrument-analysis/types";

// The chart beside a sidebar of the other blocks, taking the free height.
export function CoinPageWideLayout({
	alerts,
	calculator,
	chart,
	settingsForm,
}: CoinPageLayoutProps) {
	return (
		<SidebarLayout
			sidebar={
				<>
					{settingsForm}
					{calculator}
					{alerts}
				</>
			}
			sidebarPosition="end"
		>
			{chart}
		</SidebarLayout>
	);
}
