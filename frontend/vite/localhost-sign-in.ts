import { sign } from "@tma.js/init-data";
import type { Connect, Logger, Plugin } from "vite";

import type { Session } from "@/api/generated/models";

interface LocalhostSignInOptions {
	apiTarget: string;
	botToken: string | undefined;
	telegramID: string | undefined;
}

const backendTimeout = 3000;

const loopbackAddresses = new Set(["127.0.0.1", "::1", "::ffff:127.0.0.1"]);

/**
 * Signs the developer in when a page opens on localhost: signs init data as
 * the bot, exchanges it for a session, and sets the session cookie of the
 * backend. Works only in `vite dev`; the bot token stays in this process.
 */
export function localhostSignIn(options: LocalhostSignInOptions): Plugin {
	return {
		name: "localhost-sign-in",
		apply: (_config, { command, isPreview, mode }) =>
			command === "serve" && !isPreview && mode !== "test",
		configureServer: (server) => () => {
			// Installed after the proxy and static files, so only pages get here.
			server.middlewares.use(
				localhostSignInMiddleware(options, server.config.logger),
			);
		},
	};
}

export function localhostSignInMiddleware(
	options: LocalhostSignInOptions,
	logger: Pick<Logger, "warn">,
): Connect.NextHandleFunction {
	// Pages opened together share one sign-in: a new session ends the previous.
	let pending: Promise<string> | undefined;

	return async (request, response, next) => {
		if (!opensLocalhostPage(request)) return next();
		try {
			if (!(await signedIn(options.apiTarget, request.headers.cookie))) {
				pending ??= issueSessionCookie(options).finally(() => {
					pending = undefined;
				});
				response.appendHeader("Set-Cookie", await pending);
			}
		} catch {
			// The error is not logged: it may quote the signed data.
			logger.warn(
				`Localhost sign-in failed: check that the backend runs at ${options.apiTarget} with the TELEGRAM_BOT_TOKEN and ADMIN_TELEGRAM_ID of .env`,
			);
		}
		next();
	};
}

// The Host header alone can be forged by devices that reach `vite dev --host`.
function opensLocalhostPage({ headers, socket }: Connect.IncomingMessage) {
	return (
		headers.host === `localhost:${socket.localPort}` &&
		loopbackAddresses.has(socket.remoteAddress ?? "") &&
		Boolean(headers.accept?.includes("text/html"))
	);
}

async function signedIn(apiTarget: string, cookie: string | undefined) {
	if (!cookie) return false;
	const response = await fetch(new URL("/api/v1/me", apiTarget), {
		headers: { Cookie: cookie },
		signal: AbortSignal.timeout(backendTimeout),
	});
	if (response.status === 401) return false;
	if (!response.ok) throw new Error("Session check failed");
	return true;
}

async function issueSessionCookie({
	apiTarget,
	botToken,
	telegramID,
}: LocalhostSignInOptions) {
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
	const { expires_at, token } = (await response.json()) as Session;
	// The attributes match sessionCookieUntil in the backend.
	return `__Host-session=${token}; Path=/; Expires=${new Date(expires_at).toUTCString()}; HttpOnly; Secure; SameSite=Lax`;
}
