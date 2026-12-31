import {
	SimpleGrid,
	type SimpleGridProps,
	Stack,
	useMatches,
} from "@mantine/core";
import { useState } from "react";

import { useAppForm } from "@/components/form";
import { FormBlock } from "@/components/form-block";
import { volatilitySettingsSchema } from "@/features/analysis/schemas";
import { VolatilityFields } from "@/features/analysis/volatility-form";
import { FiltersPopover } from "@/features/analysis/volatility-settings-form/filters-popover";
import type {
	VolatilitySettings,
	VolatilitySettingsDraft,
} from "@/features/analysis/volatility-settings-form/types";

interface VolatilitySettingsFormProps {
	// Opened over the page by a button; otherwise always open in the page.
	collapsible: boolean;
	// Grid columns of the fieldsets; one per row by default.
	columns?: SimpleGridProps["cols"];
	disabled: boolean;
	initialSettings: VolatilitySettings;
	loading?: boolean;
	onCommit(settings: VolatilitySettings): void;
}

export function VolatilitySettingsForm({
	collapsible,
	columns = 1,
	disabled,
	initialSettings,
	loading,
	onCommit,
}: VolatilitySettingsFormProps) {
	const [opened, setOpened] = useState(false);
	const spacing = useMatches({ base: "xs", sm: "sm" });
	// The inputs may hold strings while being typed.
	const defaultValues: VolatilitySettingsDraft = initialSettings;
	const form = useAppForm({
		defaultValues,
		// The fields unmount when the filters close or move between the popover and
		// the page. The form keeps their values, but drops their errors.
		listeners: {
			onFieldUnmount: ({ formApi }) => void formApi.validate("change"),
		},
		onSubmit: ({ value }) => {
			onCommit(volatilitySettingsSchema.parse(value));
			setOpened(false);
		},
		validators: { onChange: volatilitySettingsSchema },
	});
	const block = (
		<FormBlock
			onSubmit={() => void form.handleSubmit()}
			// The popover rounds the corners.
			radius={collapsible ? 0 : undefined}
		>
			<Stack gap={spacing}>
				<SimpleGrid cols={columns} spacing={spacing}>
					<VolatilityFields
						fields={{ percentile: "percentile", period: "period" }}
						form={form}
						legend="Daily Volatility"
						unit="days"
					/>
					<VolatilityFields
						fields={{ percentile: "hourlyPercentile", period: "hourlyPeriod" }}
						form={form}
						legend="Hourly Volatility"
						unit="hours"
					/>
				</SimpleGrid>
				<form.AppForm>
					<form.SubmitButton disabled={disabled} loading={loading}>
						Apply settings
					</form.SubmitButton>
				</form.AppForm>
			</Stack>
		</FormBlock>
	);
	if (!collapsible) return block;
	return (
		<FiltersPopover onChange={setOpened} opened={opened}>
			{block}
		</FiltersPopover>
	);
}
