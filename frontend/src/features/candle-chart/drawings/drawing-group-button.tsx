import { ActionIcon, Menu } from "@mantine/core";
import type { Icon } from "@tabler/icons-react";
import { useState } from "react";

import type { ChartDrawingKind } from "@/api/generated/models";
import { drawingKinds } from "@/features/candle-chart/drawings/kinds";
import type { ChartTool } from "@/features/candle-chart/drawings/types";

interface DrawingGroupButtonProps {
	disabled: boolean;
	// Shown while no tool of the group is selected.
	icon: Icon;
	kinds: readonly ChartDrawingKind[];
	onSelect(tool: ChartTool | null): void;
	tool: ChartTool | null;
}

// Opens the choice of the drawing tools of a group, or cancels the selected
// one.
export function DrawingGroupButton({
	disabled,
	icon,
	kinds,
	onSelect,
	tool,
}: DrawingGroupButtonProps) {
	const [opened, setOpened] = useState(false);
	const active = kinds.find((kind) => kind === tool);
	const ButtonIcon = active ? drawingKinds[active].icon : icon;
	const handleChange = (open: boolean) => {
		if (open && active) onSelect(null);
		else setOpened(open);
	};
	return (
		// The overlay takes the press that closes the menu, which would otherwise
		// also place a point or drag a drawing on the chart.
		<Menu
			onChange={handleChange}
			opened={opened && !disabled}
			overlayProps={{ backgroundOpacity: 0 }}
			position="bottom-start"
			withOverlay
		>
			<Menu.Target>
				<ActionIcon
					disabled={disabled}
					size="input-sm"
					variant={active ? "filled" : "default"}
				>
					<ButtonIcon size={18} />
				</ActionIcon>
			</Menu.Target>
			<Menu.Dropdown>
				{kinds.map((kind) => {
					const { icon: KindIcon, label } = drawingKinds[kind];
					return (
						<Menu.Item
							key={kind}
							leftSection={<KindIcon size={18} />}
							onClick={() => onSelect(kind)}
						>
							{label}
						</Menu.Item>
					);
				})}
			</Menu.Dropdown>
		</Menu>
	);
}
