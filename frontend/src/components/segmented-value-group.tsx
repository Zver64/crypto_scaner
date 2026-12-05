import {
	Box,
	Group,
	Paper,
	SimpleGrid,
	Stack,
	Text,
	Title,
	useMantineTheme,
} from "@mantine/core";
import { themeToVars } from "@mantine/vanilla-extract";

interface SegmentedValueGroupItem {
	color?: string;
	label: string;
	secondaryValue?: string;
	value: string;
}

interface SegmentedValueGroupRow {
	ariaLabel: string;
	items: readonly SegmentedValueGroupItem[];
	key: string;
	label?: string;
	segments: readonly {
		color: string;
		key: string;
		percentage: number;
	}[];
	summary?: string;
}

interface SegmentedValueGroupProps {
	description?: string;
	rows: readonly SegmentedValueGroupRow[];
	title: string;
}

export function SegmentedValueGroup({
	description,
	rows,
	title,
}: SegmentedValueGroupProps) {
	const { colors } = themeToVars(useMantineTheme());
	return (
		<Paper withBorder radius="md" p="md" role="group" aria-label={title}>
			<Stack gap="md">
				<Stack gap={4}>
					<Title order={3} size="md">
						{title}
					</Title>
					{description ? (
						<Text c="dimmed" size="sm">
							{description}
						</Text>
					) : null}
				</Stack>
				{rows.map((row) => (
					<Stack gap="sm" key={row.key}>
						{row.label || row.summary ? (
							<Group
								justify={row.label ? "space-between" : "flex-end"}
								wrap="wrap"
							>
								{row.label ? (
									<Text fw={600} size="sm">
										{row.label}
									</Text>
								) : null}
								{row.summary ? (
									<Text c="dimmed" size="sm">
										{row.summary}
									</Text>
								) : null}
							</Group>
						) : null}
						<Box
							aria-label={row.ariaLabel}
							bg={colors.defaultHover}
							h={14}
							role="img"
							style={{ display: "flex", overflow: "hidden" }}
							w="100%"
						>
							{row.segments.map((segment) => (
								<Box
									bg={segment.color}
									key={segment.key}
									style={{ width: `${segment.percentage}%` }}
								/>
							))}
						</Box>
						<SimpleGrid cols={row.items.length} spacing="xs">
							{row.items.map((item) => (
								<Stack gap={2} key={item.label} miw={0}>
									<Text
										c={item.color ?? "dimmed"}
										fw={500}
										size="xs"
										style={{ whiteSpace: "nowrap" }}
									>
										{item.label}
									</Text>
									<Group
										align="baseline"
										gap="xs"
										style={{ rowGap: 0 }}
										wrap="wrap"
									>
										<Text c={item.color} fw={700} size="sm">
											{item.value}
										</Text>
										{item.secondaryValue ? (
											<>
												<Text c={item.color} size="xs" visibleFrom="xs">
													·
												</Text>
												<Text
													c={item.color}
													size="xs"
													w={{ base: "100%", xs: "auto" }}
												>
													{item.secondaryValue}
												</Text>
											</>
										) : null}
									</Group>
								</Stack>
							))}
						</SimpleGrid>
					</Stack>
				))}
			</Stack>
		</Paper>
	);
}
