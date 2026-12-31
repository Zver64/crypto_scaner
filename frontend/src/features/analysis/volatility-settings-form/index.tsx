import {
	SimpleGrid,
	type SimpleGridProps,
	Stack,
	useMatches,
} from "@mantine/core";

import { useAppForm } from "@/components/form";
import { FormBlock } from "@/components/form-block";
import { volatilitySettingsSchema } from "@/features/analysis/schemas";
import { VolatilityFields } from "@/features/analysis/volatility-form";
import type {
	VolatilitySettings,
	VolatilitySettingsDraft,
} from "@/features/analysis/volatility-settings-form/types";

interface VolatilitySettingsFormProps {
	// Collapsed at first, with a button that expands it; otherwise always open.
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
	const spacing = useMatches({ base: "xs", sm: "sm" });
	// The inputs may hold strings while being typed.
	const defaultValues: VolatilitySettingsDraft = initialSettings;
	const form = useAppForm({
		defaultValues,
		onSubmit: ({ value }) => onCommit(volatilitySettingsSchema.parse(value)),
		validators: { onChange: volatilitySettingsSchema },
	});
	return (
		<FormBlock
			collapse={
				collapsible ? { defaultExpanded: false, title: "Filters" } : undefined
			}
			onSubmit={() => void form.handleSubmit()}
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
}
