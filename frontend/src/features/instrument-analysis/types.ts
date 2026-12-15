import type { MantineSpacing } from "@mantine/core";
import type { ReactNode } from "react";

// The blocks of the coin page that a layout arranges.
export interface CoinPageLayoutProps {
	alerts: ReactNode;
	back: ReactNode;
	calculator: ReactNode;
	chart: ReactNode;
	gap: MantineSpacing;
	settingsForm: ReactNode;
}
