# Frontend

## Authentication

The development server proxies relative `/api` and `/health` requests to the
backend configured by `VITE_API_PROXY_TARGET` in the repository root `.env`.

Inside Telegram the Mini App exchanges its init data for a session
(`POST /api/v1/auth/session`); the generated API client (`src/api/fetch.ts`)
and the live candle WebSocket authenticate with that session token, which
`src/api/session.ts` keeps in `sessionStorage` and renews once when the backend
rejects it. In a browser the user signs in with Telegram
(`/api/v1/auth/telegram/login`) and the backend keeps the same session in the
`__Host-session` cookie: requests and the WebSocket carry no token, and a 401
from `GET /api/v1/me` shows the sign-in screen.

In development, the Vite plugin `vite/development-sign-in.ts` signs in as
`ADMIN_TELEGRAM_ID` with the bot token of the root `.env` when a page opens at
`http://localhost:3000` or at the network address of the computer
(`http://<IP address>:3000`). Vite holds that session and adds its cookie to
the `/api` requests it proxies; the browser needs no cookie. Every other
address, the tunnel included, signs in as in production.

`npm run tunnel` runs the ngrok agent from `PUBLIC_URL` (your free ngrok
domain) to Vite, which allows `.ngrok-free.dev` hosts. The repository root
`README.md` describes the one-time setup of the ngrok domain and the
development bot.

## Run

For normal development, copy `.env.example` to `.env` and configure it, then
start PostgreSQL and the backend from the repository root:

```sh
make prepare
docker compose up
```

In a separate terminal, start the frontend on the host from the repository root:

```sh
npm -C frontend run dev
```

To open the app from a phone on the same network, run
`npm -C frontend run dev -- --host` and open the network address it prints.
Anyone on that network then gets the administrator account.

The frontend is not part of the development Compose stack. Compose applies migrations automatically. Vite serves the app at
`http://localhost:3000`, reachable from Telegram at `PUBLIC_URL` through the
tunnel, and proxies its relative API and readiness requests to the backend. The title in the header
should have the ordinary text color, not yellow or red, before Market Scan or
Instrument Analysis can run.

## Verify

Run the complete frontend verification from this directory:

```sh
npm test
npm run quality
npm run build
```

`npm test` runs the pure Vitest suite. `npm run quality` runs oxlint, the oxfmt
format check, and TypeScript typechecking. `npm run build` creates the production bundle in
`dist/`; the generated directory is a local build artifact and is not committed.
