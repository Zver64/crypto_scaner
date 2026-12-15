import { ActionIcon } from "@mantine/core";
import { IconArrowLeft } from "@tabler/icons-react";

import { useTelegramBackButton } from "@/utils/telegram";

interface BackButtonProps {
	onBack(): void;
}

// Uses Telegram's native back button when available and renders one otherwise.
export function BackButton({ onBack }: BackButtonProps) {
	const hasNativeBackButton = useTelegramBackButton(onBack);
	return hasNativeBackButton ? null : (
		<ActionIcon
			aria-label="Back"
			color="gray"
			onClick={onBack}
			variant="subtle"
		>
			<IconArrowLeft size={20} />
		</ActionIcon>
	);
}
