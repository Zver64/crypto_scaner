import { ActionIcon, Divider, Flex } from "@mantine/core";
import { IconLock, IconLockOpen } from "@tabler/icons-react";
import type { ReactNode } from "react";

import type { ChartDrawingKind } from "@/api/generated/models";
import { drawingKinds } from "@/features/candle-chart/drawings/kinds";
import type { ChartTool } from "@/features/candle-chart/drawings/types";
import { RulerButton } from "@/features/candle-chart/ruler-button";

interface DrawingToolbarProps {
	// More buttons at the end.
	children?: ReactNode;
	// Disables only the figures.
	disabled: boolean;
	locked: boolean;
	onLockedChange(locked: boolean): void;
	onSelect(tool: ChartTool | null): void;
	orientation: "horizontal" | "vertical";
	tool: ChartTool | null;
}

const kinds = Object.keys(drawingKinds) as ChartDrawingKind[];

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
		// In a row, the smaller gap fits the eight buttons to the width of a small
		// phone.
		<Flex
			direction={horizontal ? "row" : "column"}
			flex="none"
			gap={horizontal ? 6 : "xs"}
			justify={horizontal ? "center" : undefined}
		>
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
