import { expect, it } from "vitest";

import type {
	CriterionRequest,
	Evaluation,
	MarketAnalysisResponse,
	VolatilityCriterionRequest,
} from "@/api/generated/models";
import {
	hasExpectedInstrumentAnalysisEvaluations,
	hasExpectedMarketScanResult,
} from "@/features/analysis/semantics";

const dailyCriterion: VolatilityCriterionRequest = {
	key: "daily_volatility",
	label: "Daily Volatility",
	name: "volatility",
	parameters: {
		minimum_range_percent: 0,
		percentile: 80,
		period: 30,
		unit: "days",
	},
};
const hourlyCriterion: CriterionRequest = {
	...dailyCriterion,
	key: "hourly_volatility",
	label: "Hourly Volatility",
	parameters: { ...dailyCriterion.parameters, period: 60, unit: "hours" },
};
const marketCapCriterion: CriterionRequest = {
	key: "market_cap",
	label: "Market Cap",
	name: "market_cap",
	parameters: { min_market_cap_usd: 0 },
};
const dailyEvaluation = (matched: boolean): Evaluation => ({
	candle_count: 30,
	from: "2026-08-01T00:00:00Z",
	key: "daily_volatility",
	label: "Daily Volatility",
	matched,
	metrics: { range_percent: 4 },
	name: "volatility",
	to: "2026-08-02T00:00:00Z",
});
const hourlyEvaluation = (matched: boolean): Evaluation => ({
	...dailyEvaluation(matched),
	candle_count: 60,
	key: "hourly_volatility",
	label: "Hourly Volatility",
});
const marketCapEvaluation: Evaluation = {
	candle_count: 0,
	from: "0001-01-01T00:00:00Z",
	key: "market_cap",
	label: "Market Cap",
	matched: true,
	metrics: { market_cap_usd: 1_000_000 },
	name: "market_cap",
	to: "0001-01-01T00:00:00Z",
};

function marketResult(evaluations: Evaluation[]): MarketAnalysisResponse {
	return {
		analyzed_count: 1,
		insufficient_data: [],
		insufficient_data_count: 0,
		items: [
			{
				evaluations,
				matched: true,
				symbol: "BTCUSDT",
			},
		],
		matched_count: 1,
		table: {
			columns: [
				{ id: "symbol", kind: "text", sortable: false, title: "Symbol" },
				{
					id: "chart",
					kind: "sparkline",
					sortable: false,
					title: "7d chart",
					window: { from: "2026-08-01T00:00:00Z", to: "2026-08-08T00:00:00Z" },
				},
			],
			default_sort: { column: "symbol", direction: "desc" },
			rows: [
				{
					cells: { chart: { series: Array(169).fill(null) } },
					markets: ["spot"],
					symbol: "BTCUSDT",
				},
			],
		},
		unresolved: [],
	};
}

it("requires every selected Market Scan evaluation", () => {
	expect(
		hasExpectedMarketScanResult(
			marketResult([dailyEvaluation(true), hourlyEvaluation(true)]),
			[dailyCriterion, hourlyCriterion, marketCapCriterion],
		),
	).toBe(false);
	expect(
		hasExpectedMarketScanResult(
			marketResult([
				dailyEvaluation(true),
				hourlyEvaluation(true),
				marketCapEvaluation,
			]),
			[dailyCriterion, hourlyCriterion, marketCapCriterion],
		),
	).toBe(true);
});

it("rejects malformed market history", () => {
	const evaluations = [
		dailyEvaluation(true),
		hourlyEvaluation(true),
		marketCapEvaluation,
	];
	const invalidPrice = marketResult(evaluations);
	invalidPrice.table.rows[0].cells.chart.series?.fill(Number.NaN, 0, 1);
	const invalidWindow = marketResult(evaluations);
	invalidWindow.table.columns[1].window = {
		from: "invalid",
		to: "2026-08-08T00:00:00Z",
	};

	expect(
		hasExpectedMarketScanResult(invalidPrice, [
			dailyCriterion,
			hourlyCriterion,
			marketCapCriterion,
		]),
	).toBe(false);
	expect(
		hasExpectedMarketScanResult(invalidWindow, [
			dailyCriterion,
			hourlyCriterion,
			marketCapCriterion,
		]),
	).toBe(false);
});

it("allows Instrument Analysis to stop after an unmatched evaluation", () => {
	expect(
		hasExpectedInstrumentAnalysisEvaluations(
			[dailyEvaluation(false)],
			[dailyCriterion, hourlyCriterion, marketCapCriterion],
		),
	).toBe(true);
	expect(
		hasExpectedInstrumentAnalysisEvaluations(
			[dailyEvaluation(true)],
			[dailyCriterion, hourlyCriterion],
		),
	).toBe(false);
});
