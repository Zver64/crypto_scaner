import {
	ActionIcon,
	Box,
	Group,
	NumberInput,
	Stack,
	Text,
	Tooltip,
} from "@mantine/core";
import { IconCheck, IconPlus, IconX } from "@tabler/icons-react";
import type { FormEvent, ReactNode } from "react";

import { TargetChange } from "@/features/price-alerts/target-change";
import type { CurrentPriceSource } from "@/features/price-alerts/types";

interface PriceAlertFormProps {
	isEditing: boolean;
	isSaving: boolean;
	limit?: number;
	limitReached: boolean;
	onCancel(): void;
	onSubmit(event: FormEvent<HTMLFormElement>): void;
	onTargetChange(target: number | string): void;
	// Live price the target's percent change is measured from.
	priceSource: CurrentPriceSource;
	// The form's submit button, with the icon, tooltip label, and lock this form
	// gives it.
	renderSubmit(props: {
		children: ReactNode;
		disabled: boolean;
		label: string;
	}): ReactNode;
	target: number | string;
	targetError?: ReactNode;
}

export function PriceAlertForm({
	isEditing,
	isSaving,
	limit,
	limitReached,
	onCancel,
	onSubmit,
	onTargetChange,
	priceSource,
	renderSubmit,
	target,
	targetError,
}: PriceAlertFormProps) {
	const formLocked = limitReached && !isEditing;
	return (
		<form onSubmit={onSubmit}>
			<Stack gap="sm">
				<NumberInput
					allowNegative={false}
					decimalScale={18}
					description="Positive USDT price, up to 18 decimal places"
					disabled={isSaving || formLocked}
					error={targetError}
					inputContainer={(input) => (
						<Group align="flex-end" gap="xs" wrap="nowrap">
							<Box flex={1} miw={0}>
								{input}
							</Box>
							{isEditing ? (
								<Tooltip label="Cancel">
									<ActionIcon
										aria-label="Cancel"
										onClick={onCancel}
										size="input-sm"
										variant="default"
									>
										<IconX size={18} />
									</ActionIcon>
								</Tooltip>
							) : null}
							{renderSubmit({
								children: isEditing ? (
									<IconCheck size={18} />
								) : (
									<IconPlus size={18} />
								),
								disabled: formLocked,
								label: isEditing ? "Save alert" : "Create alert",
							})}
						</Group>
					)}
					label={isEditing ? "Edit target" : "New target"}
					onChange={onTargetChange}
					placeholder="0.00"
					rightSection={<TargetChange source={priceSource} target={target} />}
					rightSectionPointerEvents="none"
					rightSectionWidth="12ch"
					value={target}
				/>
				{formLocked ? (
					<Text c="dimmed" size="sm">
						The limit of {limit} alerts has been reached.
					</Text>
				) : null}
			</Stack>
		</form>
	);
}
