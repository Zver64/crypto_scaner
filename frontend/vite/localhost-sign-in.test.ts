import { validate } from "@tma.js/init-data";
import type { Connect } from "vite";
import { afterEach, expect, it, vi } from "vitest";

import { localhostSignInMiddleware } from "./localhost-sign-in";

afterEach(() => {
	vi.unstubAllGlobals();
});

const botToken = "1:test-token";
const sessionCookie =
	"__Host-session=issued; Path=/; Expires=Fri, 02 Jan 2026 03:04:05 GMT; HttpOnly; Secure; SameSite=Lax";

interface Page {
	cookie?: string;
	host?: string;
	remoteAddress?: string;
}

function setup() {
	const exchanges: string[] = [];
	const backend = vi.fn<typeof fetch>(async (url, init) => {
		const headers = new Headers(init?.headers);
		if (new URL(String(url)).pathname === "/api/v1/me") {
			const valid = headers.get("Cookie") === "__Host-session=valid";
			return new Response(null, { status: valid ? 200 : 401 });
		}
		exchanges.push(headers.get("Authorization") ?? "");
		return Response.json(
			{ expires_at: "2026-01-02T03:04:05.678Z", token: "issued" },
			{ status: 201 },
		);
	});
	vi.stubGlobal("fetch", backend);
	const warn = vi.fn<(message: string) => void>();
	const middleware = localhostSignInMiddleware(
		{ apiTarget: "http://backend:8080", botToken, telegramID: "42" },
		{ warn },
	);
	/** Opens a page and returns the cookies it was given. */
	async function open({
		cookie,
		host = "localhost:3000",
		remoteAddress = "::1",
	}: Page = {}) {
		const cookies: string[] = [];
		const next = vi.fn<() => void>();
		await middleware(
			{
				headers: { accept: "text/html,*/*", cookie, host },
				socket: { localPort: 3000, remoteAddress },
			} as Connect.IncomingMessage,
			{
				appendHeader: (_name: string, value: string) => cookies.push(value),
			} as unknown as Parameters<typeof middleware>[1],
			next,
		);
		expect(next).toHaveBeenCalledExactlyOnceWith();
		return cookies;
	}
	return { backend, exchanges, open, warn };
}

it.each([undefined, "__Host-session=expired"])(
	"signs localhost in without a valid session (%s)",
	async (cookie) => {
		const { exchanges, open } = setup();
		await expect(open({ cookie })).resolves.toEqual([sessionCookie]);
		expect(exchanges).toHaveLength(1);
		const initData = exchanges[0].replace(/^tma /, "");
		await expect(validate(initData, botToken)).resolves.toMatchObject({
			user: { id: 42 },
		});
	},
);

it("keeps a valid session", async () => {
	const { exchanges, open } = setup();
	await expect(open({ cookie: "__Host-session=valid" })).resolves.toEqual([]);
	expect(exchanges).toEqual([]);
});

it("shares one session between pages opened together", async () => {
	const { exchanges, open } = setup();
	await expect(Promise.all([open(), open()])).resolves.toEqual([
		[sessionCookie],
		[sessionCookie],
	]);
	expect(exchanges).toHaveLength(1);
});

it.each<Page>([
	{ host: "example.ngrok-free.dev" },
	{ host: "localhost:4000" },
	{ host: "127.0.0.1:3000" },
	{ remoteAddress: "192.168.1.20" },
])("gives nothing to a page opened from elsewhere (%o)", async (page) => {
	const { backend, open } = setup();
	await expect(open(page)).resolves.toEqual([]);
	expect(backend).not.toHaveBeenCalled();
});

it("opens the page with one warning when the backend is unavailable", async () => {
	const { backend, open, warn } = setup();
	backend.mockRejectedValue(new TypeError("fetch failed"));
	await expect(open()).resolves.toEqual([]);
	expect(warn).toHaveBeenCalledOnce();
	expect(warn.mock.calls[0][0]).not.toContain(botToken);
});
