import type { ClientRequest } from "node:http";

import { sign } from "@tma.js/init-data";
import type { Connect, Logger, Plugin } from "vite";

import type { Session } from "@/api/generated/models";

interface DevelopmentSignInOptions {
	apiTarget: string;
	botToken: string | undefined;
	telegramID: string | undefined;
}

const backendTimeout = 3000;

const loopbackAddresses = new Set(["127.0.0.1", "::1", "::ffff:127.0.0.1"]);

const sessionCookie = "__Host-session";

/**
 * Signs the developer in on localhost and at the network address of this
 * machine: holds one session and adds it to the proxied API requests. The
 * browser gets no cookie, because it rejects a Secure one over plain HTTP at
 * an IP address. Works only in `vite dev`; the bot token stays in this process.
 */
export function developmentSignIn(options: DevelopmentSignInOptions): Plugin {
	const session = developmentSession(options);
	return {
		name: "development-sign-in",
		apply: (_config, { command, isPreview, mode }) =>
			command === "serve" && !isPreview && mode !== "test",
		// Merged into the "/api" proxy of vite.config.ts.
		config: () => ({
			server: {
				proxy: {
					"/api": {
						configure: (proxy) => {
							proxy.on("proxyReq", session.authenticate);
							proxy.on("proxyReqWs", session.authenticate);
						},
					},
				},
			},
		}),
		configureServer: (server) => () => {
			// Installed after the proxy and static files, so only pages get here.
			server.middlewares.use(session.pageMiddleware(server.config.logger));
		},
	};
}

export function developmentSession(options: DevelopmentSignInOptions) {
	let token: string | undefined;
	// Pages opened together share one sign-in: a new session ends the previous.
	let pending: Promise<void> | undefined;

	async function renew() {
		if (token && (await sessionValid(options.apiTarget, token))) return;
		token = await issueSession(options);
	}

	return {
		/** Makes sure the session is valid before a page is served. */
		pageMiddleware:
			(logger: Pick<Logger, "warn">): Connect.NextHandleFunction =>
			async (request, _response, next) => {
				if (!opensPage(request) || !addressedToThisMachine(request)) {
					return next();
				}
				try {
					pending ??= renew().finally(() => {
						pending = undefined;
					});
					await pending;
				} catch {
					// The error is not logged: it may quote the signed data.
					logger.warn(
						`Development sign-in failed: check that the backend runs at ${options.apiTarget} with the TELEGRAM_BOT_TOKEN and ADMIN_TELEGRAM_ID of .env`,
					);
				}
				next();
			},
		/** Adds the session to a request that the proxy sends to the backend. */
		authenticate(
			proxied: Pick<ClientRequest, "setHeader">,
			request: Connect.IncomingMessage,
		) {
			const { authorization, cookie } = request.headers;
			if (!token || authorization || !addressedToThisMachine(request)) return;
			proxied.setHeader("Cookie", withSessionCookie(cookie, token));
		},
	};
}

function opensPage({ headers }: Connect.IncomingMessage) {
	return Boolean(headers.accept?.includes("text/html"));
}

/**
 * Reports a request to localhost from this machine or to the IP address that
 * accepted it. The tunnel and other host names sign in as in production.
 */
function addressedToThisMachine({ headers, socket }: Connect.IncomingMessage) {
	const { localAddress, localPort, remoteAddress } = socket;
	// The Host header alone can be forged by devices that reach `vite dev --host`.
	if (headers.host === `localhost:${localPort}`) {
		return loopbackAddresses.has(remoteAddress ?? "");
	}
	// A dual-stack socket reports IPv4 addresses in the IPv4-mapped form.
	return (
		headers.host === `${localAddress?.replace(/^::ffff:/, "")}:${localPort}`
	);
}

function withSessionCookie(cookies: string | undefined, token: string) {
	const others = (cookies ?? "")
		.split(";")
		.map((cookie) => cookie.trim())
		.filter((cookie) => cookie && !cookie.startsWith(`${sessionCookie}=`));
	return [...others, `${sessionCookie}=${token}`].join("; ");
}

async function sessionValid(apiTarget: string, token: string) {
	const response = await fetch(new URL("/api/v1/me", apiTarget), {
		headers: { Cookie: withSessionCookie(undefined, token) },
		signal: AbortSignal.timeout(backendTimeout),
	});
	if (response.status === 401) return false;
	if (!response.ok) throw new Error("Session check failed");
	return true;
}

async function issueSession({
	apiTarget,
	botToken,
	telegramID,
}: DevelopmentSignInOptions) {
	if (!botToken || !telegramID) throw new Error("Sign-in is not configured");
	const initData = await sign(
		{ user: { id: Number(telegramID), first_name: "Developer" } },
		botToken,
	);
	const response = await fetch(new URL("/api/v1/auth/session", apiTarget), {
		headers: { Authorization: `tma ${initData}` },
		method: "POST",
		signal: AbortSignal.timeout(backendTimeout),
	});
	if (!response.ok) throw new Error("Session exchange failed");
	const { token } = (await response.json()) as Session;
	return token;
}
