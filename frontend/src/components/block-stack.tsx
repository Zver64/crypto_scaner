import { Flex, type FlexProps } from "@mantine/core";

import { pageGap } from "@/components/page-block/constants";

// A column of page blocks with the page gap between them.
export function BlockStack(props: Omit<FlexProps, "direction" | "gap">) {
	return <Flex direction="column" gap={pageGap} {...props} />;
}
