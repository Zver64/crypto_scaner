import { UnstyledButton } from "@mantine/core";
import { IconX } from "@tabler/icons-react";

import { useCloseScannerSettings } from "@/features/scanner-settings/use-close-scanner-settings";

export function CloseSettingsButton() {
	const closeSettings = useCloseScannerSettings();
	return (
		<UnstyledButton
			aria-label="Close scanner settings"
			display="flex"
			onClick={closeSettings}
		>
			<IconX size={20} stroke={2.5} />
		</UnstyledButton>
	);
}
