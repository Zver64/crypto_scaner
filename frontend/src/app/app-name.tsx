import { Group, Text } from "@mantine/core";

import { getAppVersion } from "@/utils/app-version";

// The app name with the app version beside it.
export function AppName() {
	return (
		<Group align="baseline" gap="xs" miw={0} wrap="nowrap">
			<Text fw={700} truncate>
				Crypto Scanner
			</Text>
			<Text c="dimmed" size="xs">
				{getAppVersion(import.meta.env.VITE_APP_VERSION)}
			</Text>
		</Group>
	);
}
