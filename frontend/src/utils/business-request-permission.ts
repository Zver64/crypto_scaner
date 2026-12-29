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
	// Whether the data of the current user (`GET /api/v1/me`) is there, kept when
	// refetching it fails, and the status its last request failed with.
	currentUserLoaded: boolean;
	currentUserErrorStatus: number | undefined;
}

// Inside Telegram the init data signs in. A browser is signed in while its
// session cookie gets the current user, and must sign in when that answers 401;
// any other failure keeps a loaded user signed in.
export function getBusinessRequestPermission({
	backendReady,
	insideTelegram,
	currentUserLoaded,
	currentUserErrorStatus,
}: BusinessRequestPermissionInput): BusinessRequestPermission {
	const signedOut = currentUserErrorStatus === 401;
	const authenticated = insideTelegram || (currentUserLoaded && !signedOut);

	return {
		allowed: authenticated && backendReady,
		authenticated,
		backendReady,
		signInRequired: !insideTelegram && signedOut,
	};
}
