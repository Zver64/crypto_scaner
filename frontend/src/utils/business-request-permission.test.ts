import { describe, expect, it } from "vitest";

import { getBusinessRequestPermission } from "@/utils/business-request-permission";

describe("getBusinessRequestPermission", () => {
	it("signs in inside Telegram without waiting for the current user", () => {
		expect(
			getBusinessRequestPermission({
				backendReady: true,
				insideTelegram: true,
				currentUserLoaded: false,
				currentUserErrorStatus: 401,
			}),
		).toEqual({
			allowed: true,
			authenticated: true,
			backendReady: true,
			signInRequired: false,
		});
	});

	it("signs a browser in once its session gets the current user", () => {
		expect(
			getBusinessRequestPermission({
				backendReady: true,
				insideTelegram: false,
				currentUserLoaded: true,
				currentUserErrorStatus: undefined,
			}),
		).toEqual({
			allowed: true,
			authenticated: true,
			backendReady: true,
			signInRequired: false,
		});
	});

	it("keeps a loaded browser user signed in until a request answers 401", () => {
		const browser = {
			backendReady: true,
			insideTelegram: false,
			currentUserLoaded: true,
		};
		expect(
			getBusinessRequestPermission({
				...browser,
				currentUserErrorStatus: 500,
			}),
		).toMatchObject({ allowed: true, signInRequired: false });
		expect(
			getBusinessRequestPermission({
				...browser,
				currentUserErrorStatus: 401,
			}),
		).toMatchObject({ allowed: false, signInRequired: true });
	});

	it("requires a browser to sign in only when the current user answers 401", () => {
		const browser = {
			backendReady: true,
			insideTelegram: false,
			currentUserLoaded: false,
		};
		expect(
			getBusinessRequestPermission({
				...browser,
				currentUserErrorStatus: 401,
			}),
		).toMatchObject({ allowed: false, signInRequired: true });
		expect(
			getBusinessRequestPermission({
				...browser,
				currentUserErrorStatus: 500,
			}),
		).toMatchObject({ allowed: false, signInRequired: false });
	});

	it("blocks requests while the backend is unavailable", () => {
		expect(
			getBusinessRequestPermission({
				backendReady: false,
				insideTelegram: true,
				currentUserLoaded: false,
				currentUserErrorStatus: undefined,
			}),
		).toMatchObject({ allowed: false, authenticated: true });
	});
});
