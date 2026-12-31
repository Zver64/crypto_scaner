import {
	Box,
	Drawer,
	getDefaultZIndex,
	Paper,
	Popover,
	Text,
	UnstyledButton,
	useMantineTheme,
} from "@mantine/core";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import { BlockStack } from "@/components/block-stack";
import { paddedPageBreakpoint } from "@/components/page-block/constants";
import { usePageViewport } from "@/components/page-viewport";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";
import { FavoritesPicker } from "@/features/favorites/favorites-picker";
import {
	volatilitySettingsFromSearch,
	type VolatilitySettingsSearch,
} from "@/routes/-volatility-settings-search";

// Under the dialog that confirms the removal of a favorite from the table.
const zIndex = getDefaultZIndex("modal") - 1;

interface CoinSwitcherProps {
	search: VolatilitySettingsSearch;
	symbol: string;
}

// The name of the open coin. Pressing it opens the favorites table, under the
// name on wide screens and in a panel at the bottom on narrow ones, to switch to
// another coin with the same volatility settings.
export function CoinSwitcher({ search, symbol }: CoinSwitcherProps) {
	const wide = useWideLayout();
	const viewport = usePageViewport();
	const { spacing } = useMantineTheme();
	const navigate = useNavigate();
	const [opened, setOpened] = useState(false);
	const close = () => setOpened(false);

	const name = (
		<UnstyledButton miw={0} onClick={() => setOpened(!opened)}>
			<Text fw={700} truncate>
				{symbol}
			</Text>
		</UnstyledButton>
	);
	// The popover and the drawer mount it only while they are open. The paper has
	// the background of the table's block, and on phones the table reaches the
	// screen edges, as on the Favorites page. It fits the height of the flex row
	// around it, so only the table scrolls.
	const favorites = (
		<Paper
			display="flex"
			flex="auto"
			miw={0}
			px={{ base: 0, [paddedPageBreakpoint]: "md" }}
			py="md"
			style={{ flexDirection: "column" }}
		>
			<BlockStack mih={0}>
				<FavoritesPicker
					onSelect={(selected) => {
						close();
						if (selected === symbol) return;
						void navigate({
							params: { symbol: selected },
							// Back leads to the page the first coin was opened from.
							replace: true,
							search,
							to: "/instruments/$symbol",
						});
					}}
					settings={volatilitySettingsFromSearch(search)}
				/>
			</BlockStack>
		</Paper>
	);

	if (wide) {
		return (
			<Popover onChange={setOpened} opened={opened} zIndex={zIndex}>
				<Popover.Target>{name}</Popover.Target>
				{/* As wide as the table, up to the width of the screen. */}
				<Popover.Dropdown
					maw={`calc(100vw - 2 * ${spacing.sm})`}
					miw={200}
					p={0}
				>
					<Box display="flex" mah={viewport.height}>
						{favorites}
					</Box>
				</Popover.Dropdown>
			</Popover>
		);
	}
	return (
		<>
			{name}
			<Drawer
				onClose={close}
				opened={opened}
				padding={0}
				position="bottom"
				// A fixed height keeps the symbol filter in place while it shortens
				// the table, above the phone keyboard.
				size="80%"
				styles={{ body: { height: "100%" } }}
				// A focus trap would focus the symbol filter and open the keyboard.
				trapFocus={false}
				withCloseButton={false}
				zIndex={zIndex}
			>
				<Box className="above-safe-area" display="flex" h="100%">
					{favorites}
				</Box>
			</Drawer>
		</>
	);
}
