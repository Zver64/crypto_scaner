import { Button, SimpleGrid, useMantineTheme } from "@mantine/core";
import { themeToVars } from "@mantine/vanilla-extract";

import type { FuturesGridCountFits } from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";
import type { GridInput } from "@/features/instrument-analysis/grid-estimator/calculator/types";
import { GRID_COUNT_FIT_WIDTH } from "@/features/instrument-analysis/grid-estimator/config";
import type { GridCountRange } from "@/features/instrument-analysis/grid-estimator/estimate";
import { marketField } from "@/features/instrument-analysis/grid-estimator/fields";
import type {
	GridInputField,
	GridMarket,
} from "@/features/instrument-analysis/grid-estimator/types";
import type { useGridCalculatorForm } from "@/features/instrument-analysis/grid-estimator/use-grid-calculator-form";
import type { useGridMarket } from "@/features/instrument-analysis/grid-estimator/use-grid-market";

interface GridPriceInputsProps extends Pick<
	ReturnType<typeof useGridMarket>,
	"commitError" | "commitField" | "gridCountWarning"
> {
	committed: GridInput;
	disabled: boolean;
	form: ReturnType<typeof useGridCalculatorForm>;
	// The nearest grid counts that spend the investment fully, shown beside the
	// grid count.
	gridCountFits: FuturesGridCountFits | null;
	// The grid counts Binance accepts.
	gridCounts: GridCountRange | null;
	investmentAsset: string;
	market: GridMarket;
	// The smallest investment Binance accepts, with its currency.
	minimumInvestment: string | null;
	priceUnit: string;
}

// The typed prices, grid count, and investment of a grid calculator. Each is
// checked and committed on blur or Enter, and restored on Escape.
export function GridPriceInputs({
	commitError,
	commitField,
	committed,
	disabled,
	form,
	gridCountFits,
	gridCountWarning,
	gridCounts,
	investmentAsset,
	market,
	minimumInvestment,
	priceUnit,
}: GridPriceInputsProps) {
	const { colors, radiusDefault, spacing } = themeToVars(useMantineTheme());
	// The radius of a section's outer corners, inside the input's border.
	const sectionRadius = `calc(${radiusDefault} - 1px)`;
	// Keeps the value apart from the section buttons' dividers.
	const fitPadding = `calc(${GRID_COUNT_FIT_WIDTH}px + ${spacing.sm})`;
	const inputs: {
		allowDecimal: boolean;
		fits?: FuturesGridCountFits;
		label: string;
		name: GridInputField;
		placeholder?: string;
		warning?: string;
	}[] = [
		{
			allowDecimal: true,
			label: `Lower price (${priceUnit})`,
			name: "lowerPrice",
		},
		{
			allowDecimal: true,
			label: `Upper price (${priceUnit})`,
			name: "upperPrice",
		},
		{
			allowDecimal: false,
			// Futures grids always show both buttons, disabled without a count.
			fits:
				market === "spot"
					? undefined
					: (gridCountFits ?? { isFit: false, next: null, previous: null }),
			label: "Grid count",
			name: "gridCount",
			placeholder: gridCounts
				? `${gridCounts.min}–${gridCounts.max}`
				: undefined,
			warning: gridCountWarning ?? undefined,
		},
		{
			allowDecimal: true,
			label: `${investmentAsset} investment`,
			name: "investment",
			placeholder: minimumInvestment ? `≥ ${minimumInvestment}` : undefined,
		},
	];
	return (
		<SimpleGrid cols={2} spacing="md">
			{inputs.map(
				({ allowDecimal, fits, label, name, placeholder, warning }) => (
					<form.AppField
						key={name}
						listeners={{
							onBlur: ({ fieldApi }) => {
								if (fieldApi.state.meta.errors.length === 0) commitField(name);
							},
						}}
						name={marketField(market, name)}
						validators={{ onBlur: ({ value }) => commitError(name, value) }}
					>
						{(field) => {
							// Sets a value as if it was typed and committed.
							const commitValue = (value: string) => {
								field.handleChange(value);
								field.handleBlur();
							};
							// The warning describes the committed value, so it is hidden
							// while the field holds another one.
							const isCommitted = field.state.value === committed[name];
							// A button filling a whole section of the input, divided from
							// the value by a line.
							const fitButton = (
								count: number | null,
								side: "left" | "right",
							) => (
								<Button
									disabled={disabled || count === null}
									h="100%"
									onClick={() => {
										if (count !== null) commitValue(String(count));
									}}
									onMouseDown={(event) => event.preventDefault()}
									px={0}
									style={{
										border: 0,
										...(side === "left"
											? {
													borderBottomLeftRadius: sectionRadius,
													borderRight: `1px solid ${colors.defaultBorder}`,
													borderTopLeftRadius: sectionRadius,
												}
											: {
													borderBottomRightRadius: sectionRadius,
													borderLeft: `1px solid ${colors.defaultBorder}`,
													borderTopRightRadius: sectionRadius,
												}),
									}}
									radius={0}
									variant="default"
									w="100%"
								>
									{count ?? "—"}
								</Button>
							);
							return (
								<field.NumberField
									allowDecimal={allowDecimal}
									asString
									// The browser's history of typed values would cover the
									// calculator.
									autoComplete="off"
									disabled={disabled}
									label={label}
									leftSection={fits && fitButton(fits.previous, "left")}
									leftSectionPointerEvents="all"
									leftSectionWidth={GRID_COUNT_FIT_WIDTH}
									placeholder={placeholder}
									onKeyDown={(event) => {
										if (event.key === "Enter") {
											event.preventDefault();
											field.handleBlur();
										}
										if (event.key === "Escape") {
											event.preventDefault();
											commitValue(committed[name]);
										}
									}}
									required
									rightSection={fits && fitButton(fits.next, "right")}
									rightSectionPointerEvents="all"
									rightSectionWidth={GRID_COUNT_FIT_WIDTH}
									styles={
										fits && {
											input: {
												// A committed count that spends the investment fully
												// is green.
												...(isCommitted && fits.isFit
													? { color: colors.green[6] }
													: {}),
												paddingInlineEnd: fitPadding,
												paddingInlineStart: fitPadding,
											},
										}
									}
									warning={isCommitted ? warning : undefined}
								/>
							);
						}}
					</form.AppField>
				),
			)}
		</SimpleGrid>
	);
}
