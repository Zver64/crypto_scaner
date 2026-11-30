import { Button, Paper, Stack, Text, Title } from "@mantine/core";
import { useLocation } from "@tanstack/react-router";

import { ShellContentCenter } from "@/components/shell-content-center";
import { describeSignInError } from "@/utils/api-error";

// The browser sign-in: the backend redirects to Telegram and back with the
// session cookie.
export function SignIn() {
	const error = useLocation({
		select: (location) => describeSignInError(location.searchStr),
	});

	return (
		<ShellContentCenter>
			<Paper maw={420} p={{ base: "xs", sm: "xl" }} radius="lg" shadow="sm">
				<Stack align="center" gap="sm" ta="center">
					<Title order={1} size="h2">
						Crypto Scanner
					</Title>
					{error ? <Text>{error}</Text> : null}
					<Button component="a" href="/api/v1/auth/telegram/login">
						Sign in with Telegram
					</Button>
				</Stack>
			</Paper>
		</ShellContentCenter>
	);
}
