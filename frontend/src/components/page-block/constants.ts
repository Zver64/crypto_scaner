import type { MantineBreakpoint } from "@mantine/core";

// The breakpoint from which the page has padding; below it, on phones, page
// blocks reach the screen edges.
export const paddedPageBreakpoint = "sm" satisfies MantineBreakpoint;

// The page padding. A string zero: AppShell skips a falsy base padding and then
// offsets the page by nothing, leaving it under the header.
export const pagePadding = { base: "0", [paddedPageBreakpoint]: "sm" };

// The padding inside an ordinary page block.
export const blockPadding = { base: "xs", [paddedPageBreakpoint]: "md" };

// The space between the blocks of a page.
export const pageGap = { base: "sm", [paddedPageBreakpoint]: "md" };
