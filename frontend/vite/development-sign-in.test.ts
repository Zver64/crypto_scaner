import { validate } from "@tma.js/init-data";
import type { Connect } from "vite";
import { afterEach, expect, it, vi } from "vitest";

import { developmentSession } from "./development-sign-in";

afterEach(() => {
	vi.unstubAllGlobals();
});

const botToken = "1:test-token";

interface Source {
	authorization?: string;
	cookie?: string;
	host?: string;
	localAddress?: string;
	remoteAddress?: string;
}

const phone: Source = {
	host: "192.168.1.10:3000",
	localAddress: "::ffff:192.168.1.10",
	remoteAddress: "::ffff:192.168.1.20",
};

function incoming({
	host = "localhost:3000",
	localAddress = "::1",
	remoteAddress = "::1",
	...headers
}: Source) {
	return {
		headers: { accept: "text/html,*/*", host, ...headers },
		socket: { localAddress, localPort: 3000, remoteAddress },
	} as Connect.IncomingMessage;
}

function setup() {
	const exchanges: string[] = [];
	let valid = "";
	const backend = vi.fn<typeof fetch>(async (url, init) => {
		const headers = new Headers(init?.headers);
		if (new URL(String(url)).pathname === "/api/v1/me") {
			const accepted = headers.get("Cookie") === `__Host-session=${valid}`;
			return new Response(null, { status: accepted ? 200 : 401 });
		}
		exchanges.push(headers.get("Authorization") ?? "");
		valid = `issued-${exchanges.length}`;
		return Response.json({ token: valid }, { status: 201 });
	});
	vi.stubGlobal("fetch", backend);
	const warn = vi.fn<(message: string) => void>();
	const session = developmentSession({
		apiTarget: "http://backend:8080",
		botToken,
		telegramID: "42",
	});
	const middleware = session.pageMiddleware({ warn });

	async function open(source: Source = {}) {
		const next = vi.fn<() => void>();
		await middleware(
			incoming(source),
			{} as Parameters<typeof middleware>[1],
			next,
		);
		expect(next).toHaveBeenCalledExactlyOnceWith();
	}
	/** Proxies a request and returns the Cookie header set for the backend. */
	function proxiedCookie(source: Source = {}) {
		const setHeader = vi.fn<(name: string, value: unknown) => never>();
		session.authenticate({ setHeader }, incoming(source));
		return setHeader.mock.calls.find(([name]) => name === "Cookie")?.[1];
	}
	return {
		backend,
		exchanges,
		expire: () => {
			valid = "";
		},
		open,
		proxiedCookie,
		warn,
	};
}

it("shares one session between localhost and the network address", async () => {
	const { exchanges, open, proxiedCookie } = setup();
	await Promise.all([open(), open(phone)]);
	await open();
	expect(exchanges).toHaveLength(1);
	await expect(
		validate(exchanges[0].replace(/^tma /, ""), botToken),
	).resolves.toMatchObject({ user: { id: 42 } });
	expect(proxiedCookie()).toBe("__Host-session=issued-1");
	expect(proxiedCookie(phone)).toBe("__Host-session=issued-1");
});

it("renews a session the backend rejects", async () => {
	const { expire, open, proxiedCookie } = setup();
	await open();
	expire();
	await open();
	expect(proxiedCookie()).toBe("__Host-session=issued-2");
});

it("replaces only the session cookie of the browser", async () => {
	const { open, proxiedCookie } = setup();
	await open();
	expect(proxiedCookie({ cookie: "a=1; __Host-session=old; b=2" })).toBe(
		"a=1; b=2; __Host-session=issued-1",
	);
});

it("leaves a request with its own authorization alone", async () => {
	const { open, proxiedCookie } = setup();
	await open();
	expect(proxiedCookie({ authorization: "Bearer own" })).toBeUndefined();
});

it.each<Source>([
	{ host: "example.ngrok-free.dev" },
	{ host: "localhost:4000" },
	{ remoteAddress: "192.168.1.20" },
	{ ...phone, host: "192.168.1.10:4000" },
	{ ...phone, host: "192.168.1.11:3000" },
	{ ...phone, host: "computer.local:3000" },
])("gives nothing to a request addressed elsewhere (%o)", async (source) => {
	const { backend, open, proxiedCookie } = setup();
	await open(source);
	expect(backend).not.toHaveBeenCalled();
	await open();
	expect(proxiedCookie(source)).toBeUndefined();
});

it("opens the page with one warning when the backend is unavailable", async () => {
	const { backend, open, proxiedCookie, warn } = setup();
	backend.mockRejectedValue(new TypeError("fetch failed"));
	await open();
	expect(proxiedCookie()).toBeUndefined();
	expect(warn).toHaveBeenCalledOnce();
	expect(warn.mock.calls[0][0]).not.toContain(botToken);
});
