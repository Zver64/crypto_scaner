import { Center, Loader, Text } from "@mantine/core";

import { PageBlock } from "@/components/page-block";
import { blockPadding } from "@/components/page-block/constants";

interface CoinChartPlaceholderProps {
	failed: boolean;
}

// Holds the chart's place while the indicator catalog loads, or explains why
// the chart cannot be shown.
export function CoinChartPlaceholder({ failed }: CoinChartPlaceholderProps) {
	return (
		<PageBlock component="section" p={blockPadding}>
			<Center mih={200}>
				{failed ? (
					<Text c="dimmed" size="sm">
						The chart is unavailable. Please try again later.
					</Text>
				) : (
					<Loader aria-label="Loading chart" />
				)}
			</Center>
		</PageBlock>
	);
}
