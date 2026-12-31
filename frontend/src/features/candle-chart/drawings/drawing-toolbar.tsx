import { ActionIcon, Divider, Flex } from "@mantine/core";
import { IconLock, IconLockOpen } from "@tabler/icons-react";
import type { ReactNode } from "react";

import type { ChartDrawingKind } from "@/api/generated/models";
import { DrawingGroupButton } from "@/features/candle-chart/drawings/drawing-group-button";
import {
	drawingGroupIcons,
	drawingKinds,
} from "@/features/candle-chart/drawings/kinds";
import type { ChartTool } from "@/features/candle-chart/drawings/types";
import { RulerButton } from "@/features/candle-chart/ruler-button";

interface DrawingToolbarProps {
	// More buttons at the end.
	children?: ReactNode;
	// Disables only the drawing tools.
	disabled: boolean;
	locked: boolean;
	onLockedChange(locked: boolean): void;
	onSelect(tool: ChartTool | null): void;
	orientation: "horizontal" | "vertical";
	tool: ChartTool | null;
}

const kinds = Object.keys(drawingKinds) as ChartDrawingKind[];
const groups = (
	Object.keys(drawingGroupIcons) as (keyof typeof drawingGroupIcons)[]
).map((group) => ({
	group,
	icon: drawingGroupIcons[group],
	kinds: kinds.filter((kind) => drawingKinds[kind].group === group),
}));

export function DrawingToolbar({
	children,
	disabled,
	locked,
	onLockedChange,
	onSelect,
	orientation,
	tool,
}: DrawingToolbarProps) {
	const horizontal = orientation === "horizontal";
	return (
		<Flex
			direction={horizontal ? "row" : "column"}
			flex="none"
			gap="xs"
			justify={horizontal ? "center" : undefined}
		>
			{groups.map(({ group, icon, kinds }) => (
				<DrawingGroupButton
					disabled={disabled}
					icon={icon}
					key={group}
					kinds={kinds}
					onSelect={onSelect}
					tool={tool}
				/>
			))}
			<Divider orientation={horizontal ? "vertical" : "horizontal"} />
			<RulerButton onSelect={onSelect} tool={tool} />
			<ActionIcon
				aria-label="Lock drawings"
				onClick={() => onLockedChange(!locked)}
				size="input-sm"
				variant={locked ? "filled" : "default"}
			>
				{locked ? <IconLock size={18} /> : <IconLockOpen size={18} />}
			</ActionIcon>
			{children}
		</Flex>
	);
}
