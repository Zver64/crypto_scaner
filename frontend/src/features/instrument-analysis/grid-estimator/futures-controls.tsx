import { SegmentedControl } from "@mantine/core";
import { useSelector } from "@tanstack/react-form";

import { futuresGridMaxLeverage } from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";
import { DIRECTION_OPTIONS } from "@/features/instrument-analysis/grid-estimator/config";
import { marketField } from "@/features/instrument-analysis/grid-estimator/fields";
import type { GridMarket } from "@/features/instrument-analysis/grid-estimator/types";
import type { useGridCalculatorForm } from "@/features/instrument-analysis/grid-estimator/use-grid-calculator-form";
import { leverageScaleValues } from "@/features/instrument-analysis/grid-estimator/utils";

interface FuturesControlsProps {
	// The contract's own maximum leverage; null when it is unknown.
	contractMaxLeverage: number | null;
	disabled: boolean;
	form: ReturnType<typeof useGridCalculatorForm>;
	market: GridMarket;
}

// The position direction and leverage of a futures grid.
export function FuturesControls({
	contractMaxLeverage,
	disabled,
	form,
	market,
}: FuturesControlsProps) {
	const maxLeverage = useSelector(form.store, (state) =>
		futuresGridMaxLeverage(
			state.values.markets[market].direction,
			contractMaxLeverage,
		),
	);
	return (
		<>
			<form.Field
				listeners={{
					// A direction with a lower maximum lowers the leverage to it.
					onChange: ({ value }) => {
						const leverageField = marketField(market, "leverage");
						const max = futuresGridMaxLeverage(value, contractMaxLeverage);
						if (form.getFieldValue(leverageField) > max) {
							form.setFieldValue(leverageField, max);
						}
					},
				}}
				name={marketField(market, "direction")}
			>
				{(field) => (
					<SegmentedControl
						aria-label="Position direction"
						data={DIRECTION_OPTIONS}
						disabled={disabled}
						fullWidth
						onChange={field.handleChange}
						size="xs"
						value={field.state.value}
					/>
				)}
			</form.Field>
			<form.AppField name={marketField(market, "leverage")}>
				{(field) => (
					<field.ScaleSliderField
						disabled={disabled}
						formatValue={(value) => `${value}×`}
						label="Leverage"
						max={maxLeverage}
						min={1}
						scaleLabels={leverageScaleValues(maxLeverage).map((value) => ({
							label: `${value}×`,
							position:
								maxLeverage > 1 ? ((value - 1) / (maxLeverage - 1)) * 100 : 0,
						}))}
						step={1}
					/>
				)}
			</form.AppField>
		</>
	);
}
