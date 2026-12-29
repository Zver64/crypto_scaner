import type {
	CriterionRequest,
	Evaluation,
	VolatilityCriterionRequest,
} from "@/api/generated/models";
import type { AnalysisCriteria } from "@/features/analysis/criteria";
import { criterionKeys } from "@/features/analysis/identifiers";
import { usdPerMillion } from "@/utils/market-cap";

export interface MarketScanCriteria extends AnalysisCriteria {
	minimumMarketCapMillions: number;
	minimumRangePercent: number;
}

export const marketScanCriteriaConstraints = {
	minimumMarketCapMillions: { minimum: 0 },
	minimumRangePercent: { minimum: 0 },
} as const;

export function volatilityCriterionSelection(
	criteria: MarketScanCriteria,
): VolatilityCriterionRequest {
	return {
		key: criterionKeys.volatility,
		label: "Volatility",
		name: "volatility",
		parameters: {
			minimum_range_percent: criteria.minimumRangePercent,
			percentile: criteria.percentile,
			period: criteria.period,
			unit: criteria.unit,
		},
	};
}

export function criterionSelections(
	criteria: MarketScanCriteria,
): CriterionRequest[] {
	return [
		volatilityCriterionSelection(criteria),
		{
			key: criterionKeys.marketCap,
			label: "Market Cap",
			name: "market_cap",
			parameters: {
				min_market_cap_usd: criteria.minimumMarketCapMillions * usdPerMillion,
			},
		},
	];
}

export interface VolatilityEvaluation {
	candleCount: number;
	from: string;
	matched: boolean;
	rangePercent: number;
	to: string;
}

export function volatilityEvaluation(
	evaluations: readonly Evaluation[],
	instanceKey: string = criterionKeys.volatility,
): VolatilityEvaluation | undefined {
	const evaluation = evaluations.find(({ key }) => key === instanceKey);
	const rangePercent = evaluation?.metrics.range_percent;
	if (!evaluation || rangePercent === undefined) {
		return undefined;
	}

	return {
		candleCount: evaluation.candle_count,
		from: evaluation.from,
		matched: evaluation.matched,
		rangePercent,
		to: evaluation.to,
	};
}
