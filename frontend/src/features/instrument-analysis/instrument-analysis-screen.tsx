import type { CandleInterval } from "@/api/generated/models";
import { RefreshingOverlay } from "@/components/refreshing-overlay";
import { sidebarColumns } from "@/components/sidebar-layout/constants";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";
import { VolatilitySettingsForm } from "@/features/analysis/volatility-settings-form";
import type { VolatilitySettings } from "@/features/analysis/volatility-settings-form/types";
import { CoinChart } from "@/features/instrument-analysis/coin-chart";
import { CoinPageNarrowLayout } from "@/features/instrument-analysis/coin-page-narrow-layout";
import { CoinPageWideLayout } from "@/features/instrument-analysis/coin-page-wide-layout";
import { CurrentPrice } from "@/features/instrument-analysis/current-price";
import { GridCalculator } from "@/features/instrument-analysis/grid-estimator/grid-calculator";
import { useCoinPage } from "@/features/instrument-analysis/use-coin-page";
import { PriceAlertsPanel } from "@/features/price-alerts/price-alerts-panel";
import { ChartIndicatorsButton } from "@/features/scanner-settings/chart-indicators-button";
import { useAdministrator } from "@/features/settings/use-administrator";
import { baseAssetOfUsdtSymbol } from "@/utils/base-asset";

interface InstrumentAnalysisScreenProps {
	chartInterval: CandleInterval;
	onChartIntervalChange(interval: CandleInterval): void;
	onSettingsCommit(settings: VolatilitySettings): void;
	settings: VolatilitySettings;
	symbol: string;
}

export function InstrumentAnalysisScreen({
	chartInterval,
	onChartIntervalChange,
	onSettingsCommit,
	settings,
	symbol,
}: InstrumentAnalysisScreenProps) {
	// Wide screens and narrow ones arrange the blocks in layouts of their own.
	const wide = useWideLayout();
	const page = useCoinPage(symbol, settings);
	const administrator = useAdministrator(page.allowed);
	const { isFetching } = page.analysis;

	const settingsForm = (
		<VolatilitySettingsForm
			collapsible
			columns={sidebarColumns}
			disabled={!page.allowed}
			initialSettings={settings}
			loading={isFetching}
			onCommit={onSettingsCommit}
		/>
	);
	const chart = (
		<CoinChart
			actions={administrator ? <ChartIndicatorsButton /> : null}
			drawings={page.drawings}
			drawingsEditable={wide}
			failed={page.indicators.failed}
			fillHeight={wide}
			interval={chartInterval}
			onIntervalChange={onChartIntervalChange}
			priceLevels={page.gridLevels ?? undefined}
			ready={page.indicators.catalogs !== undefined}
			source={page.chartSource}
			symbol={symbol}
		/>
	);
	const calculator = page.calculatorReady ? (
		<RefreshingOverlay
			label="Refreshing the grid calculator"
			visible={isFetching}
		>
			<GridCalculator
				{...page.calculator}
				baseAsset={baseAssetOfUsdtSymbol(symbol)}
			/>
		</RefreshingOverlay>
	) : null;
	const alerts = page.allowed ? (
		<PriceAlertsPanel
			currentPrice={<CurrentPrice source={page.chartSource} />}
			priceSource={page.chartSource}
			symbol={symbol}
		/>
	) : null;

	const Layout = wide ? CoinPageWideLayout : CoinPageNarrowLayout;
	return (
		<Layout
			alerts={alerts}
			calculator={calculator}
			chart={chart}
			settingsForm={settingsForm}
		/>
	);
}
