import { Loader, SimpleGrid, Text } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import {
	getListUsersQueryKey,
	type listUsersResponseSuccess,
	useDeleteUser,
	useListUsers,
	useUpdateUser,
} from "@/api/generated/api";
import type { User } from "@/api/generated/models";
import { BlockStack } from "@/components/block-stack";
import { PageBlock } from "@/components/page-block";
import { blockPadding, pageGap } from "@/components/page-block/constants";
import { UserRemovalConfirmation } from "@/features/user-settings/user-removal-confirmation";
import { UserRow } from "@/features/user-settings/user-row";
import {
	deleteUserErrorMessage,
	formatUserName,
	updateUserErrorMessage,
} from "@/features/user-settings/utils";

const selectUsers = (response: listUsersResponseSuccess) => response.data.items;

export function UserSettings() {
	const queryClient = useQueryClient();
	const [removing, setRemoving] = useState<User>();
	const users = useListUsers({
		query: { retry: false, select: selectUsers },
	});
	const deleteMutation = useDeleteUser({
		mutation: {
			onError: (error) => {
				notifications.show({
					color: "red",
					message: deleteUserErrorMessage(error),
					title: "User was not deleted",
				});
			},
			onSettled: () => {
				setRemoving(undefined);
				return queryClient.invalidateQueries({
					queryKey: getListUsersQueryKey(),
				});
			},
		},
	});
	const updateMutation = useUpdateUser({
		mutation: {
			onError: (error) => {
				notifications.show({
					color: "red",
					message: updateUserErrorMessage(error),
					title: "User was not changed",
				});
			},
			onSettled: () =>
				queryClient.invalidateQueries({ queryKey: getListUsersQueryKey() }),
		},
	});

	if (users.isPending) {
		return (
			<PageBlock p={blockPadding}>
				<Loader aria-label="Loading users" />
			</PageBlock>
		);
	}
	if (users.isLoadingError) {
		return (
			<PageBlock p={blockPadding}>
				<Text c="red" size="sm">
					Users could not be loaded.
				</Text>
			</PageBlock>
		);
	}
	return (
		<BlockStack>
			<PageBlock p={blockPadding}>
				<Text c="dimmed" size="sm">
					Add users from the chat with the bot.
				</Text>
			</PageBlock>
			{/* Cards fill the width two or three per row on wider screens. */}
			<SimpleGrid cols={{ base: 1, sm: 2, xl: 3 }} spacing={pageGap}>
				{users.data.map((user) => (
					<UserRow
						disabled={deleteMutation.isPending || updateMutation.isPending}
						key={user.telegram_id}
						onDelete={() => setRemoving(user)}
						onStrategyAlertsChange={(enabled) =>
							updateMutation.mutate({
								data: { strategy_alerts: enabled },
								telegramId: user.telegram_id,
							})
						}
						user={user}
					/>
				))}
			</SimpleGrid>
			<UserRemovalConfirmation
				isPending={deleteMutation.isPending}
				name={removing ? formatUserName(removing) : undefined}
				onCancel={() => setRemoving(undefined)}
				onConfirm={() => {
					if (removing)
						deleteMutation.mutate({ telegramId: removing.telegram_id });
				}}
			/>
		</BlockStack>
	);
}
