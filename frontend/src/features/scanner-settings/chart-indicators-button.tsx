import { ActionIcon, Paper, Popover } from "@mantine/core";
import { IconChartLine } from "@tabler/icons-react";
import { useState } from "react";

import { ChartIndicatorsTable } from "@/features/scanner-settings/chart-indicators-table";

// The space left between the popover and the edges of the screen.
const screenPadding = 5;

// Opens the choice of the indicators the charts draw. The list loads when the
// popover opens, since only then is its content mounted.
export function ChartIndicatorsButton() {
	const [opened, setOpened] = useState(false);
	return (
		<Popover
			middlewares={{ size: { padding: screenPadding } }}
			onChange={setOpened}
			opened={opened}
			position="bottom-end"
		>
			<Popover.Target>
				<ActionIcon
					onClick={() => setOpened(!opened)}
					size="input-sm"
					variant="default"
				>
					<IconChartLine size={18} />
				</ActionIcon>
			</Popover.Target>
			{/* Fits the screen, so a long list scrolls. */}
			<Popover.Dropdown p={0} style={{ overflowY: "auto" }}>
				{/* Has the background of the sticky table header. */}
				<Paper>
					<ChartIndicatorsTable />
				</Paper>
			</Popover.Dropdown>
		</Popover>
	);
}
