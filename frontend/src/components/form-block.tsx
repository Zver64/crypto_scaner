import { Box, Collapse, Group, Text, UnstyledButton } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { IconChevronDown, IconChevronUp } from "@tabler/icons-react";
import type { ReactNode } from "react";

import { PageBlock } from "@/components/page-block";
import { blockPadding } from "@/components/page-block/constants";

interface FormBlockProps {
	children: ReactNode;
	// Adds a titled button that expands and collapses the block; without it the
	// block is open. It may come and go, for example with the screen width: the
	// fields stay mounted.
	collapse?: { defaultExpanded: boolean; title: string };
	onSubmit(): void;
}

// A page block that is an HTML form.
export function FormBlock({ children, collapse, onSubmit }: FormBlockProps) {
	const [expanded, { toggle }] = useDisclosure(collapse?.defaultExpanded);
	const Chevron = expanded ? IconChevronUp : IconChevronDown;
	return (
		<PageBlock
			component="form"
			onSubmit={(event) => {
				event.preventDefault();
				onSubmit();
			}}
		>
			{collapse ? (
				<UnstyledButton
					onClick={toggle}
					p={blockPadding}
					// The focus ring is drawn inside: on phones the block reaches the
					// screen edges, which would cut it off.
					style={{ outlineOffset: -2 }}
					w="100%"
				>
					<Group justify="space-between" wrap="nowrap">
						<Text fw={500} size="sm">
							{collapse.title}
						</Text>
						<Chevron size={18} />
					</Group>
				</UnstyledButton>
			) : null}
			{/* The default mode, Activity, unmounts the fields' effects, and
			TanStack Form then drops their validation errors. */}
			<Collapse
				expanded={!collapse || expanded}
				keepMountedMode="display-none"
				// A block that stops being collapsible is open at once.
				transitionDuration={collapse ? undefined : 0}
			>
				<Box
					pb={blockPadding}
					pt={collapse ? undefined : blockPadding}
					px={blockPadding}
				>
					{children}
				</Box>
			</Collapse>
		</PageBlock>
	);
}
