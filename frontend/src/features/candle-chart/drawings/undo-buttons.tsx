import { ActionIcon } from "@mantine/core";
import { IconArrowBackUp, IconArrowForwardUp } from "@tabler/icons-react";

interface UndoButtonsProps {
	canRedo: boolean;
	canUndo: boolean;
	onRedo(): void;
	onUndo(): void;
}

export function UndoButtons({
	canRedo,
	canUndo,
	onRedo,
	onUndo,
}: UndoButtonsProps) {
	return (
		<>
			<ActionIcon
				aria-label="Undo"
				disabled={!canUndo}
				onClick={onUndo}
				size="input-sm"
				variant="default"
			>
				<IconArrowBackUp size={18} />
			</ActionIcon>
			<ActionIcon
				aria-label="Redo"
				disabled={!canRedo}
				onClick={onRedo}
				size="input-sm"
				variant="default"
			>
				<IconArrowForwardUp size={18} />
			</ActionIcon>
		</>
	);
}
