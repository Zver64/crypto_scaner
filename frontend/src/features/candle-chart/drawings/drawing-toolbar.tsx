import { ActionIcon, Divider, Stack } from "@mantine/core";
import { IconLock, IconLockOpen } from "@tabler/icons-react";

import type { ChartDrawingKind } from "@/api/generated/models";
import { drawingKinds } from "@/features/candle-chart/drawings/kinds";
import type { ChartTool } from "@/features/candle-chart/drawings/types";
import { RulerButton } from "@/features/candle-chart/ruler-button";

interface DrawingToolbarProps {
	// Disables only the figures; the ruler needs no saved drawings.
	disabled: boolean;
	locked: boolean;
	onLockedChange(locked: boolean): void;
	onSelect(tool: ChartTool | null): void;
	tool: ChartTool | null;
}

const kinds = Object.keys(drawingKinds) as ChartDrawingKind[];

export function DrawingToolbar({
	disabled,
	locked,
	onLockedChange,
	onSelect,
	tool,
}: DrawingToolbarProps) {
	return (
		<Stack flex="none" gap="xs">
			{kinds.map((kind) => {
				const { icon: KindIcon, label } = drawingKinds[kind];
				const active = tool === kind;
				return (
					<ActionIcon
						aria-label={label}
						disabled={disabled}
						key={kind}
						onClick={() => onSelect(active ? null : kind)}
						size="input-sm"
						variant={active ? "filled" : "default"}
					>
						<KindIcon size={18} />
					</ActionIcon>
				);
			})}
			<RulerButton onSelect={onSelect} tool={tool} />
			<Divider />
			<ActionIcon
				aria-label="Lock drawings"
				onClick={() => onLockedChange(!locked)}
				size="input-sm"
				variant={locked ? "filled" : "default"}
			>
				{locked ? <IconLock size={18} /> : <IconLockOpen size={18} />}
			</ActionIcon>
		</Stack>
	);
}
