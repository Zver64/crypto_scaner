import { Center, Loader, Text } from "@mantine/core";

import { PageBlock } from "@/components/page-block";

interface CoinChartPlaceholderProps {
	failed: boolean;
	paperPadding: string;
}

// Holds the chart's place while the indicator catalog loads, or explains why
// the chart cannot be shown.
export function CoinChartPlaceholder({
	failed,
	paperPadding,
}: CoinChartPlaceholderProps) {
	return (
		<PageBlock component="section" p={paperPadding}>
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
