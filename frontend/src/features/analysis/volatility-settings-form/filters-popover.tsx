import {
	getDefaultZIndex,
	Group,
	Popover,
	Text,
	UnstyledButton,
	useMantineTheme,
} from "@mantine/core";
import { useHotkeys } from "@mantine/hooks";
import { IconChevronDown, IconChevronUp } from "@tabler/icons-react";
import type { ReactNode } from "react";

import { PageBlock } from "@/components/page-block";
import {
	blockPadding,
	paddedPageBreakpoint,
} from "@/components/page-block/constants";

// Above the page content; the sticky page tabs and the app header cover it
// while the page scrolls, as they cover the button.
const zIndex = getDefaultZIndex("app") - 2;

interface FiltersPopoverProps {
	children: ReactNode;
	onChange(opened: boolean): void;
	opened: boolean;
}

// A page block with a button that opens the filters under it, over the page
// content. The two touch and look like one block.
export function FiltersPopover({
	children,
	onChange,
	opened,
}: FiltersPopoverProps) {
	const { defaultRadius } = useMantineTheme();
	const Chevron = opened ? IconChevronUp : IconChevronDown;
	// The popover sees Escape only while the focus is inside, and the preset
	// buttons drop the focus.
	useHotkeys(opened ? [["Escape", () => onChange(false)]] : []);
	return (
		<Popover
			// A touch closes the filters only when it ends as a tap: closing them on
			// `touchstart` could remove the overlay before the click of a slow tap.
			clickOutsideEvents={["mousedown"]}
			// The filters scroll with the page. Hiding them once the button leaves
			// the screen would also take the focus from an input.
			hideDetached={false}
			// Always under the button, up to the bottom of the screen.
			middlewares={{ flip: false, size: true }}
			offset={0}
			onChange={onChange}
			opened={opened}
			// Invisible, over the page content: a press outside only closes the
			// filters and does not reach what is under it.
			overlayProps={{
				backgroundOpacity: 0,
				// iOS sends the mouse events of a tap only to clickable elements.
				onClick: () => onChange(false),
				style: { WebkitTapHighlightColor: "transparent" },
				zIndex: zIndex - 1,
			}}
			returnFocus
			trapFocus
			width="target"
			withOverlay
			zIndex={zIndex}
		>
			<PageBlock
				style={
					opened
						? { borderBottomLeftRadius: 0, borderBottomRightRadius: 0 }
						: undefined
				}
			>
				<Popover.Target>
					<UnstyledButton
						onClick={() => onChange(!opened)}
						p={blockPadding}
						// The focus ring is drawn inside: on phones the block reaches the
						// screen edges, which would cut it off.
						style={{ outlineOffset: -2 }}
						w="100%"
					>
						<Group justify="space-between" wrap="nowrap">
							<Text fw={500} size="sm">
								Filters
							</Text>
							<Chevron size={18} />
						</Group>
					</UnstyledButton>
				</Popover.Target>
			</PageBlock>
			<Popover.Dropdown
				bdrs={{ base: 0, [paddedPageBreakpoint]: defaultRadius }}
				// Takes the focus itself: a focused input would open the phone
				// keyboard.
				data-autofocus
				p={0}
				style={{
					borderTopLeftRadius: 0,
					borderTopRightRadius: 0,
					overflowY: "auto",
				}}
			>
				{children}
			</Popover.Dropdown>
		</Popover>
	);
}
