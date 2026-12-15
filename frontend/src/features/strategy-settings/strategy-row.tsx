import { Badge, Button, Code, Group, Stack, Switch, Text } from "@mantine/core";
import { themeToVars } from "@mantine/vanilla-extract";

import type { Strategy } from "@/api/generated/models";
import { PageBlock } from "@/components/page-block";
import { SignalDirectionIcon } from "@/features/strategy-settings/signal-direction-icon";
import { StrategyId } from "@/features/strategy-settings/strategy-id";
import {
	marketCapRangeLabel,
	strategyBuysLabel,
} from "@/features/strategy-settings/utils";

interface StrategyRowProps {
	disabled: boolean;
	onDelete(): void;
	onEdit(): void;
	onEnabledChange(enabled: boolean): void;
	// Whether the strategy is open in the editor beside the list.
	selected?: boolean;
	strategy: Strategy;
}

export function StrategyRow({
	disabled,
	onDelete,
	onEdit,
	onEnabledChange,
	selected = false,
	strategy,
}: StrategyRowProps) {
	const { rules } = strategy;
	const marketCap = marketCapRangeLabel(strategy.coins);
	return (
		<PageBlock
			p="xs"
			radius="sm"
			style={
				selected
					? (theme) => ({
							borderColor: themeToVars(theme).colors.primaryColors.filled,
						})
					: undefined
			}
			withBorder
		>
			<Stack gap={6}>
				<Group justify="space-between" wrap="nowrap">
					<Group gap="xs" miw={0} wrap="nowrap">
						{rules.signal ? (
							<SignalDirectionIcon direction={rules.direction} />
						) : null}
						<Text fw={700} truncate>
							{strategy.name}
						</Text>
						{strategy.valid ? null : (
							<Badge color="red" size="xs" variant="light">
								Invalid
							</Badge>
						)}
					</Group>
					<Switch
						aria-label={`Evaluate ${strategy.name}`}
						checked={strategy.enabled}
						disabled={disabled}
						onChange={(event) => onEnabledChange(event.currentTarget.checked)}
						size="sm"
					/>
				</Group>
				{strategy.problem === undefined ? null : (
					<Text c="red" size="xs" style={{ whiteSpace: "pre-wrap" }}>
						{strategy.problem}
					</Text>
				)}
				<Code block>{rules.expression}</Code>
				{[
					{ expression: rules.exit_expression, title: "Exit" },
					{ expression: rules.take_profit_expression, title: "Take profit" },
					{ expression: rules.stop_loss_expression, title: "Stop loss" },
				].map(({ expression, title }) =>
					expression === "" ? null : (
						<Stack gap={2} key={title}>
							<Text c="dimmed" size="xs">
								{title}
							</Text>
							<Code block>{expression}</Code>
						</Stack>
					),
				)}
				{rules.signal ? (
					marketCap === undefined ? null : (
						<Text c="dimmed" size="xs">
							Market cap {marketCap}
						</Text>
					)
				) : (
					<Text c="dimmed" size="xs">
						{strategyBuysLabel(rules)}
						{marketCap === undefined ? null : `; market cap ${marketCap}`}
					</Text>
				)}
				{strategy.message === "" ? null : (
					<Text size="xs" style={{ whiteSpace: "pre-wrap" }}>
						{strategy.message}
					</Text>
				)}
				<Group justify="space-between" wrap="nowrap">
					<StrategyId id={strategy.id} />
					<Group gap="xs" wrap="nowrap">
						<Button
							disabled={disabled}
							onClick={onEdit}
							size="compact-xs"
							variant="subtle"
						>
							Edit
						</Button>
						<Button
							color="red"
							disabled={disabled}
							onClick={onDelete}
							size="compact-xs"
							variant="subtle"
						>
							Delete
						</Button>
					</Group>
				</Group>
			</Stack>
		</PageBlock>
	);
}
