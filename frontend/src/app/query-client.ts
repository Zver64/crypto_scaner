import {
	MutationCache,
	QueryCache,
	QueryClient,
	matchQuery,
} from "@tanstack/react-query";

import { recheckCurrentUser } from "@/api/current-user";
import { getGetCurrentUserQueryKey } from "@/api/generated/api";
import { handleUserAccessError } from "@/features/favorites/access-block";
import {
	removeUserScopeQueries,
	userQueryScope,
} from "@/features/favorites/user-query-scope";
import { apiErrorCode } from "@/utils/api-error";
import {
	type QueryErrorNotification,
	showQueryErrorNotification,
} from "@/utils/query-error-notification";
import { insideTelegram } from "@/utils/telegram";

// Type aliases, not interfaces: without an index signature a misspelled meta
// key fails typecheck.
type AppQueryMeta = {
	errorNotification?: QueryErrorNotification;
	// A 401 or 403 blocks the Telegram user's favorites access for a while.
	userScoped?: boolean;
};

type AppMutationMeta = {
	userScoped?: boolean;
};

declare module "@tanstack/react-query" {
	interface Register {
		queryMeta: AppQueryMeta;
		mutationMeta: AppMutationMeta;
	}
}

const currentUserKey = getGetCurrentUserQueryKey();

// A 401 in a browser means its session cookie ended: refetching the current
// user shows the sign-in screen when it answers 401 too. Inside Telegram the
// session renews from init data instead.
function checkBrowserSession(queryClient: QueryClient, error: unknown) {
	if ((error as { status?: unknown }).status !== 401 || insideTelegram()) {
		return;
	}
	void recheckCurrentUser(queryClient);
}

// Query errors are reported here from each query's meta, once per failed
// fetch, instead of in screen effects.
export function createQueryClient() {
	const queryClient: QueryClient = new QueryClient({
		mutationCache: new MutationCache({
			onError: (error, _variables, _result, mutation) => {
				checkBrowserSession(queryClient, error);
				if (mutation.meta?.userScoped) {
					handleUserAccessError(queryClient, error);
				}
			},
		}),
		queryCache: new QueryCache({
			onError: (error, query) => {
				if (!matchQuery({ exact: true, queryKey: currentUserKey }, query)) {
					checkBrowserSession(queryClient, error);
				}
				const { errorNotification, userScoped } = query.meta ?? {};
				if (userScoped) handleUserAccessError(queryClient, error);
				if (
					!errorNotification ||
					(errorNotification.initialLoadOnly &&
						query.state.data !== undefined) ||
					(errorNotification.ignoredCode !== undefined &&
						apiErrorCode(error) === errorNotification.ignoredCode)
				) {
					return;
				}
				showQueryErrorNotification(errorNotification, error);
			},
		}),
	});
	// The cache keeps only the current Telegram user's queries: adding one
	// drops those of any other user.
	queryClient.getQueryCache().subscribe((event) => {
		if (event.type !== "added") return;
		const scope = userQueryScope(event.query.queryKey);
		if (scope === undefined) return;
		removeUserScopeQueries(queryClient, (queryScope) => queryScope !== scope);
	});
	return queryClient;
}
