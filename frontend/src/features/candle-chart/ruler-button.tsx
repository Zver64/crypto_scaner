import { ActionIcon } from "@mantine/core";
import { IconRuler } from "@tabler/icons-react";

import type { ChartTool } from "@/features/candle-chart/drawings/types";

interface RulerButtonProps {
	onSelect(tool: ChartTool | null): void;
	tool: ChartTool | null;
}

export function RulerButton({ onSelect, tool }: RulerButtonProps) {
	const active = tool === "measure";
	return (
		<ActionIcon
			onClick={() => onSelect(active ? null : "measure")}
			size="input-sm"
			variant={active ? "filled" : "default"}
		>
			<IconRuler size={18} />
		</ActionIcon>
	);
}
