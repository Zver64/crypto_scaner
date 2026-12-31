import { PageStack } from "@/components/page-stack";
import { SidebarLayout } from "@/components/sidebar-layout";
import { sidebarColumns } from "@/components/sidebar-layout/constants";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";
import { VolatilitySettingsForm } from "@/features/analysis/volatility-settings-form";
import type { VolatilitySettingsStateProps } from "@/features/analysis/volatility-settings-form/types";
import { CoinList, type CoinListProps } from "@/features/coin-list/coin-list";
import {
	PageNavigation,
	type PageNavigationProps,
} from "@/features/navigation/page-navigation";
import { useBusinessRequestPermission } from "@/utils/business-request-context";

interface CoinListPageProps
	extends VolatilitySettingsStateProps, Omit<CoinListProps, "settings"> {
	// The coins are being analyzed under the applied settings.
	applying: boolean;
	page: PageNavigationProps["current"];
}

// A main page that lists coins under the volatility settings in its sidebar.
export function CoinListPage({
	applying,
	onSettingsCommit,
	page,
	settings,
	title,
	...list
}: CoinListPageProps) {
	const permission = useBusinessRequestPermission();
	const wide = useWideLayout();
	return (
		<PageStack>
			<PageNavigation current={page} title={title} />
			<SidebarLayout
				sidebar={
					<VolatilitySettingsForm
						collapsible={!wide}
						columns={sidebarColumns}
						disabled={!permission.allowed}
						initialSettings={settings}
						loading={applying}
						onCommit={onSettingsCommit}
					/>
				}
				sidebarPosition="start"
			>
				<CoinList {...list} settings={settings} title={title} />
			</SidebarLayout>
		</PageStack>
	);
}
