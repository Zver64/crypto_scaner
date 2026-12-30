import { Button } from "@mantine/core";
import { type QueryClient, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";

import {
	getGetCurrentUserQueryKey,
	getGetReadinessQueryKey,
	useDeleteSession,
} from "@/api/generated/api";
import { closeSavedDrawingsQueues } from "@/features/chart-drawings/saved-drawings";

// Drops the signed-out user's data, then refetches the current user, whose 401
// shows the sign-in screen.
function resetQueries(queryClient: QueryClient) {
	const currentUser = getGetCurrentUserQueryKey();
	const kept = new Set([
		queryClient.getQueryCache().find({ exact: true, queryKey: currentUser }),
		queryClient
			.getQueryCache()
			.find({ exact: true, queryKey: getGetReadinessQueryKey() }),
	]);
	queryClient.removeQueries({ predicate: (query) => !kept.has(query) });
	void queryClient.resetQueries({ exact: true, queryKey: currentUser });
}

// Ends the browser session kept in the session cookie and returns to the home
// page, where the sign-in screen appears.
export function SignOutButton() {
	const queryClient = useQueryClient();
	const navigate = useNavigate();
	const signOut = useDeleteSession({
		mutation: {
			onSuccess: async () => {
				// The session has ended, so unsaved changes cannot be kept anymore.
				closeSavedDrawingsQueues(queryClient);
				await navigate({ ignoreBlocker: true, to: "/" });
				resetQueries(queryClient);
			},
		},
	});

	return (
		<Button
			loading={signOut.isPending}
			onClick={() => signOut.mutate()}
			size="compact-xs"
			variant="subtle"
		>
			Sign out
		</Button>
	);
}
