import {
	Box,
	Group,
	Paper,
	Stack,
	Text,
	Title,
	useMantineTheme,
} from "@mantine/core";
import { themeToVars } from "@mantine/vanilla-extract";
import type Decimal from "decimal.js";

import type {
	FuturesGridEstimate,
	FuturesGridLiquidation,
} from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";
import {
	formatAmount,
	liquidationRangeBar,
} from "@/features/instrument-analysis/grid-estimator/estimate";
import { LegendItem } from "@/features/instrument-analysis/grid-estimator/legend-item";

interface LiquidationRangeBarProps {
	currentPrice: number | null;
	estimate: FuturesGridEstimate;
	liquidations: readonly FuturesGridLiquidation[];
	priceUnit: string;
}

const MARKER_WIDTH = 3;

// Shows the grid range, the current price, and the liquidation prices on one
// scale, so it is clear how close the liquidations sit to the grid. A neutral
// grid has a liquidation for each side.
export function LiquidationRangeBar({
	currentPrice,
	estimate,
	liquidations,
	priceUnit,
}: LiquidationRangeBarProps) {
	const formatPrice = (price: Decimal | number) =>
		formatAmount(price, priceUnit);
	const { colors } = themeToVars(useMantineTheme());
	const { lowerPrice, upperPrice } = estimate;
	const bar = liquidationRangeBar(
		lowerPrice,
		upperPrice,
		currentPrice,
		liquidations,
	);
	const grid = `${formatPrice(lowerPrice)} – ${formatPrice(upperPrice)}`;
	const current = currentPrice === null ? null : formatPrice(currentPrice);
	const legend = liquidations.map(({ price, side }) => ({
		key: side,
		label:
			liquidations.length === 1
				? "Liquidation"
				: side === "long"
					? "Long liquidation"
					: "Short liquidation",
		value: price ? formatPrice(price) : null,
	}));
	const markers = [
		{ color: colors.text, key: "current", position: bar.currentPosition },
		...liquidations.map(({ side }, index) => ({
			color: colors.red[6],
			key: `${side}-liquidation`,
			position: bar.liquidationPositions[index],
		})),
	];

	return (
		<Paper withBorder radius="md" p="md" role="group" aria-label="Liquidation">
			<Stack gap="sm">
				<Group justify="space-between" wrap="wrap">
					<Title order={3} size="md">
						Liquidation
					</Title>
					<Text c={bar.isInsideGrid ? "red" : "dimmed"} size="sm">
						{bar.summary}
					</Text>
				</Group>
				<Box
					aria-label={`Grid ${grid}${current ? `, current price ${current}` : ""}${legend
						.map(({ label, value }) =>
							value ? `, ${label.toLowerCase()} price ${value}` : "",
						)
						.join("")}. ${bar.summary}`}
					bg={colors.defaultHover}
					h={14}
					pos="relative"
					role="img"
					w="100%"
				>
					<Box
						bg={colors.teal[6]}
						h="100%"
						left={`${bar.gridStartPosition}%`}
						pos="absolute"
						w={`${bar.gridEndPosition - bar.gridStartPosition}%`}
					/>
					{markers.map(({ color, key, position }) =>
						position === null ? null : (
							<Box
								bg={color}
								h="100%"
								key={key}
								left={`calc(${position}% - ${MARKER_WIDTH / 2}px)`}
								pos="absolute"
								w={MARKER_WIDTH}
							/>
						),
					)}
				</Box>
				<Group gap="md" justify="space-between" wrap="wrap">
					<LegendItem color={colors.teal[6]} label="Grid" value={grid} />
					{legend.map(({ key, label, value }) => (
						<LegendItem
							color={colors.red[6]}
							key={key}
							label={label}
							value={value ?? "None"}
						/>
					))}
				</Group>
			</Stack>
		</Paper>
	);
}
