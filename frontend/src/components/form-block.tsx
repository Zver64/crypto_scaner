import type { PaperProps } from "@mantine/core";
import type { ReactNode } from "react";

import { PageBlock } from "@/components/page-block";
import { blockPadding } from "@/components/page-block/constants";

interface FormBlockProps {
	children: ReactNode;
	onSubmit(): void;
	radius?: PaperProps["radius"];
}

// A page block that is an HTML form.
export function FormBlock({ children, onSubmit, radius }: FormBlockProps) {
	return (
		<PageBlock
			component="form"
			onSubmit={(event) => {
				event.preventDefault();
				onSubmit();
			}}
			p={blockPadding}
			radius={radius}
		>
			{children}
		</PageBlock>
	);
}
