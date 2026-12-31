import {
	Box,
	getDefaultZIndex,
	type MantineSize,
	ScrollArea,
	SegmentedControl,
	useMatches,
} from "@mantine/core";

import { paddedPageBreakpoint } from "@/components/page-block/constants";
import { headerContentHeight } from "@/components/page-viewport";

// Above the page content and under the app header.
const zIndex = getDefaultZIndex("app") - 1;

interface PageTabsProps<Value extends string> {
	items: readonly { label: string; value: Value }[];
	onChange(value: Value): void;
	value: Value;
}

// A switch between pages that stays under the app header while the page
// scrolls. The tabs share the whole width and scroll sideways when they do not
// fit.
export function PageTabs<Value extends string>({
	items,
	onChange,
	value,
}: PageTabsProps<Value>) {
	// Phones keep the tabs large enough for fingers.
	const size = useMatches<MantineSize>(
		{ base: "md", [paddedPageBreakpoint]: "sm" },
		{ getInitialValueInEffect: false },
	);
	return (
		<Box
			className="page-background"
			pos="sticky"
			style={{ zIndex }}
			top={headerContentHeight}
		>
			<ScrollArea scrollbars="x" type="never">
				<SegmentedControl<Value>
					data={items}
					fullWidth
					miw="max-content"
					onChange={onChange}
					radius="md"
					size={size}
					value={value}
					withItemsBorders={false}
				/>
			</ScrollArea>
		</Box>
	);
}
