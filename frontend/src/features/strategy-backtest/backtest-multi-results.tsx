import { BacktestCoinSummary } from "@/features/strategy-backtest/backtest-coin-summary";
import type { BacktestRun } from "@/features/strategy-backtest/types";

interface BacktestMultiResultsProps {
	run: BacktestRun;
}

export function BacktestMultiResults({ run }: BacktestMultiResultsProps) {
	return (
		<>
			{run.items.map((item) => (
				<BacktestCoinSummary key={item.symbol} item={item} run={run} />
			))}
		</>
	);
}
