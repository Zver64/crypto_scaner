import type { QueryClient } from "@tanstack/react-query";

import { getGetCurrentUserQueryKey } from "@/api/generated/api";

// Refetches the current user: inside Telegram its request renews a rejected
// session; in a browser its 401 shows the sign-in screen.
export function recheckCurrentUser(queryClient: QueryClient): Promise<void> {
	return queryClient.invalidateQueries({
		exact: true,
		queryKey: getGetCurrentUserQueryKey(),
	});
}
