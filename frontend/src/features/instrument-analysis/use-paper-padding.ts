import { useMatches } from "@mantine/core";

// The padding inside the blocks of the coin page.
export function usePaperPadding() {
	return useMatches({ base: "xs", sm: "md" });
}
