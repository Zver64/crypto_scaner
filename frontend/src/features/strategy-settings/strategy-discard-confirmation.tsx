import { ConfirmationDialog } from "@/components/confirmation-dialog";

interface StrategyDiscardConfirmationProps {
	// Whether closing the strategy with unsaved changes waits for an answer.
	opened: boolean;
	onCancel(): void;
	onConfirm(): void;
}

export function StrategyDiscardConfirmation({
	opened,
	onCancel,
	onConfirm,
}: StrategyDiscardConfirmationProps) {
	return (
		<ConfirmationDialog
			confirmLabel="Discard"
			content={
				opened
					? {
							title: "Discard changes?",
							description: "The open strategy has unsaved changes.",
						}
					: undefined
			}
			isPending={false}
			onCancel={onCancel}
			onConfirm={onConfirm}
		/>
	);
}
