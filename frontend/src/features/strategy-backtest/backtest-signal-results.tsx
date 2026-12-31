import { Text } from "@mantine/core";

import type { BacktestSignal, StrategyBacktest } from "@/api/generated/models";
import { BlockStack } from "@/components/block-stack";
import { EmptyState } from "@/components/empty-state";
import { PageBlock } from "@/components/page-block";
import { blockPadding } from "@/components/page-block/constants";
import { BacktestSignalSummary } from "@/features/strategy-backtest/backtest-signal-summary";
import { BacktestSignalTable } from "@/features/strategy-backtest/backtest-signal-table";
import {
	noCandlesMessage,
	signalExplanation,
} from "@/features/strategy-backtest/utils";

interface BacktestSignalResultsProps {
	backtest: StrategyBacktest;
	// Whether a period limited the backtest.
	period: boolean;
	signal: BacktestSignal;
}

// How the price moved after the signals compared with every candle, or how
// often a simple signal fired, then the signals themselves. Without signals,
// one empty state replaces them.
export function BacktestSignalResults({
	backtest,
	period,
	signal,
}: BacktestSignalResultsProps) {
	if (signal.occurrences.length === 0) {
		return (
			<EmptyState
				description={
					backtest.from === null
						? noCandlesMessage(period)
						: "The entry did not turn true on this coin in the stored history."
				}
				title="No signals"
			/>
		);
	}
	return (
		<BlockStack>
			{signal.evaluation === null ? null : (
				<PageBlock p={blockPadding}>
					<Text c="dimmed" size="sm">
						{signalExplanation(
							backtest.direction,
							signal.evaluation.window,
							signal.evaluation.target_ratio,
						)}
					</Text>
				</PageBlock>
			)}
			<BacktestSignalSummary signal={signal} />
			<BacktestSignalTable
				direction={backtest.direction}
				indicatorColumns={backtest.indicator_columns}
				signal={signal}
			/>
		</BlockStack>
	);
}
