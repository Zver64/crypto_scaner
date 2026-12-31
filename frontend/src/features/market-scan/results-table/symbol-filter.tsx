import { TextInput } from "@mantine/core";

interface SymbolFilterProps {
	label: string;
	onChange(symbolFilter: string): void;
	value: string;
}

// Filters the rows of a results table by symbol.
export function SymbolFilter({ label, onChange, value }: SymbolFilterProps) {
	return (
		<TextInput
			aria-label={label}
			onChange={(event) => onChange(event.currentTarget.value)}
			placeholder="Filter by symbol, e.g. BTC"
			value={value}
		/>
	);
}
