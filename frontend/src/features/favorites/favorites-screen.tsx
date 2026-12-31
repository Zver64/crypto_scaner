import { Stack } from "@mantine/core";
import { useState } from "react";

import { PageStack } from "@/components/page-stack";
import { SidebarLayout } from "@/components/sidebar-layout";
import { sidebarColumns } from "@/components/sidebar-layout/constants";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";
import { VolatilitySettingsForm } from "@/features/analysis/volatility-settings-form";
import type { VolatilitySettingsStateProps } from "@/features/analysis/volatility-settings-form/types";
import { FavoritesTable } from "@/features/favorites/favorites-table";
import { useFavoritesAnalysis } from "@/features/favorites/use-favorites-analysis";
import type { ResultsTableStateProps } from "@/features/market-scan/results-table/types";
import { PageNavigation } from "@/features/navigation/page-navigation";
import { useBusinessRequestPermission } from "@/utils/business-request-context";

export function FavoritesScreen({
	initialSettings,
	onSettingsCommit,
	onSortChange,
	onSymbolFilterChange,
	sort,
	symbolFilter,
}: VolatilitySettingsStateProps & ResultsTableStateProps) {
	const permission = useBusinessRequestPermission();
	const wide = useWideLayout();
	const [settings, setSettings] = useState(initialSettings);
	const analysis = useFavoritesAnalysis(settings);
	return (
		<PageStack gap="md">
			<PageNavigation current="favorites" title="Favorites" />
			<SidebarLayout
				gap="md"
				sidebar={
					<VolatilitySettingsForm
						collapsible={!wide}
						columns={sidebarColumns}
						disabled={!permission.allowed}
						initialSettings={initialSettings}
						// The previous table stays visible while new settings are analyzed.
						loading={analysis.query.isPlaceholderData}
						onCommit={(nextSettings) => {
							setSettings(nextSettings);
							onSettingsCommit(nextSettings);
						}}
					/>
				}
				sidebarPosition="start"
			>
				<Stack flex={wide ? 1 : undefined} gap="md">
					<FavoritesTable
						analysis={analysis}
						fillHeight={wide}
						onSortChange={onSortChange}
						onSymbolFilterChange={onSymbolFilterChange}
						sort={sort}
						symbolFilter={symbolFilter}
					/>
				</Stack>
			</SidebarLayout>
		</PageStack>
	);
}
