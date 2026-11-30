export interface BusinessRequestPermission {
	allowed: boolean;
	authenticated: boolean;
	backendReady: boolean;
	// A browser without a session, which must sign in with Telegram.
	signInRequired: boolean;
}

interface BusinessRequestPermissionInput {
	backendReady: boolean;
	insideTelegram: boolean;
	// The current user (`GET /api/v1/me`) loaded, or the status it failed with.
	currentUserLoaded: boolean;
	currentUserErrorStatus: number | undefined;
}

// Inside Telegram the init data signs in. A browser is signed in while its
// session cookie gets the current user, and must sign in when that answers 401.
export function getBusinessRequestPermission({
	backendReady,
	insideTelegram,
	currentUserLoaded,
	currentUserErrorStatus,
}: BusinessRequestPermissionInput): BusinessRequestPermission {
	const authenticated = insideTelegram || currentUserLoaded;

	return {
		allowed: authenticated && backendReady,
		authenticated,
		backendReady,
		signInRequired:
			!insideTelegram && !currentUserLoaded && currentUserErrorStatus === 401,
	};
}
