import type { ReactNode } from "react";

// The blocks of the coin page that a layout arranges.
export interface CoinPageLayoutProps {
	alerts: ReactNode;
	calculator: ReactNode;
	chart: ReactNode;
	settingsForm: ReactNode;
}
