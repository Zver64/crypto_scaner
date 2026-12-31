import { TextInput } from "@mantine/core";

import {
	blockPadding,
	paddedPageBreakpoint,
} from "@/components/page-block/constants";

interface SymbolFilterProps {
	label: string;
	onChange(symbolFilter: string): void;
	value: string;
}

// Filters the rows of a results table by symbol. On phones, where page blocks
// reach the screen edges, it lines up with the contents of the blocks.
export function SymbolFilter({ label, onChange, value }: SymbolFilterProps) {
	return (
		<TextInput
			aria-label={label}
			onChange={(event) => onChange(event.currentTarget.value)}
			placeholder="Filter by symbol, e.g. BTC"
			px={{ base: blockPadding.base, [paddedPageBreakpoint]: 0 }}
			value={value}
		/>
	);
}
