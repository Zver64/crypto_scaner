import { ActionIcon, Menu } from "@mantine/core";
import { IconLogout, IconSettings, IconUser } from "@tabler/icons-react";
import { Link } from "@tanstack/react-router";
import type { ComponentProps } from "react";

import { useSignOut } from "@/app/use-sign-out";
import { useSettingsOpen } from "@/features/settings/use-settings-open";
import { insideTelegram } from "@/utils/telegram";

interface UserMenuProps {
	administrator: boolean;
}

// The menu of the signed-in user in the header.
export function UserMenu({ administrator }: UserMenuProps) {
	const settingsOpen = useSettingsOpen();
	// Kept outside the dropdown, which unmounts when the menu closes, so a
	// reopened menu still knows that the request is pending.
	const signOut = useSignOut();

	return (
		<Menu position="bottom-end">
			<Menu.Target>
				<ActionIcon aria-label="User menu" color="gray" variant="subtle">
					<IconUser size={20} />
				</ActionIcon>
			</Menu.Target>
			<Menu.Dropdown>
				<Menu.Label c="bright" fz="sm">
					{administrator ? "Administrator" : "User"}
				</Menu.Label>
				{administrator ? (
					<Menu.Item
						leftSection={<IconSettings size={16} />}
						// The props are typed so that TypeScript still checks the path.
						renderRoot={(props: ComponentProps<"a">) => (
							// Inside the settings it replaces the history entry, as their tabs
							// do, so closing them returns to the page they were opened from.
							<Link {...props} replace={settingsOpen} to="/admin" />
						)}
					>
						Scanner settings
					</Menu.Item>
				) : null}
				{/* Inside Telegram the init data signs in, so there is no session. */}
				{insideTelegram() ? null : (
					<Menu.Item
						disabled={signOut.isPending}
						leftSection={<IconLogout size={16} />}
						onClick={() => signOut.mutate()}
					>
						Sign out
					</Menu.Item>
				)}
			</Menu.Dropdown>
		</Menu>
	);
}
