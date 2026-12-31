# Crypto Scanner

A Telegram Mini App for scanning cryptocurrency markets and inspecting individual instruments. It combines Binance price history with CoinGecko market-cap data to help find actively moving, sufficiently liquid markets.

## Features

- Scan markets by volatility, lookback period, percentile, and minimum market cap
- Browse leading cryptocurrencies by market cap
- Inspect price history and volatility statistics for an instrument
- Estimate spot-grid parameters from recent market behavior
- Add users through the Telegram bot and manage them in the app settings

## Tech stack

- **Backend:** Go, PostgreSQL, pgx, and sqlc
- **Frontend:** React, TypeScript, Vite, TanStack Router and Query, and Mantine
- **Market data:** Binance and CoinGecko
- **Infrastructure:** Docker Compose and GitHub Actions

## Getting started

### Prerequisites

- Docker with Docker Compose
- [mise](https://mise.jdx.dev), [activated in your shell](https://mise.jdx.dev/getting-started.html#activate-mise), which installs Go and Node.js at the versions in [`mise.toml`](mise.toml)
- A Telegram bot token and your Telegram user ID
- An [ngrok](https://ngrok.com) account with its free static domain, and the [ngrok agent](https://ngrok.com/download) signed in with `ngrok config add-authtoken <token>`

### 1. Configure the application

```sh
git clone https://github.com/Zver64/crypto_scaner.git
cd crypto_scaner
cp .env.example .env
```

Everyday work in a browser goes through `http://localhost:3000`, which signs you in as the administrator. Telegram needs the tunnel: the Mini App of your own development bot and sign-in with Telegram in a browser work at your permanent HTTPS ngrok domain, as in production. Edit `.env` and set at least:

- `PUBLIC_URL` — your ngrok domain, `https://<domain>`
- `TELEGRAM_BOT_TOKEN` — token of your personal development bot, issued by [BotFather](https://t.me/BotFather)
- `TELEGRAM_OIDC_CLIENT_ID` and `TELEGRAM_OIDC_CLIENT_SECRET` — Client ID and Client Secret from BotFather → your bot → Login Widget → Switch to OpenID Connect Login
- `ADMIN_TELEGRAM_ID` — Telegram user ID for the initial administrator
- `POSTGRES_PASSWORD` — password for the local database

In BotFather, set the bot's Mini App URL to `PUBLIC_URL`, and in Login Widget (OpenID Connect) add `<PUBLIC_URL>/api/v1/auth/telegram/callback` to Redirect URIs.

The remaining settings have development-friendly defaults. See [`.env.example`](.env.example) for all available options.

### 2. Install dependencies

```sh
mise install
make prepare
```

This installs Go, Node.js, and the Go and npm dependencies, and configures the repository's Git hooks.

### 3. Start the backend

```sh
docker compose up
```

Docker Compose starts PostgreSQL, applies database migrations, and serves the API at `http://127.0.0.1:8080`. An embedded Swagger UI API dashboard is available only in development: open `http://127.0.0.1:8080/docs/` in a browser. The raw OpenAPI contract is at `http://127.0.0.1:8080/openapi.yaml`.

### 4. Start the frontend

In another terminal:

```sh
npm -C frontend run dev
```

The development server proxies API requests to the backend. Open `http://localhost:3000`: it signs you in without Telegram.

To open the app from a phone on the same network, start the development server with `--host` and open the network address it prints:

```sh
npm -C frontend run dev -- --host
```

Anyone on that network then gets the administrator account.

To use the app from Telegram, run the ngrok agent from `PUBLIC_URL` to the development server in another terminal:

```sh
npm -C frontend run tunnel
```

Then open the Mini App through your development bot, or open `PUBLIC_URL` in a browser and sign in with Telegram.

## Common commands

| Command | Description |
| --- | --- |
| `make check` | Run backend and frontend checks and tests |
| `make test-db` | Run the backend tests, including the database ones, against the running Compose PostgreSQL |
| `make install-cli` | Install the `scanner` CLI and its zsh completion |
| `make generate` | Regenerate OpenAPI bindings, sqlc SQL bindings, and the frontend API client |
| `make generate-backend` | Regenerate Go API types and strict server bindings from the OpenAPI contract |
| `make generate-sqlc` | Regenerate Go SQL bindings from sqlc queries |
| `make generate-frontend` | Regenerate the Orval React Query client and TypeScript DTOs |
| `npm -C frontend run build` | Create a production frontend build |
| `make migrate-up` | Apply pending database migrations manually |
| `make migrate-down` | Roll back one database migration |

Generated API and SQL artifacts are committed. After changing `backend/internal/httpapi/openapi/openapi.yaml` or sqlc queries, run `make generate`; CI regenerates the artifacts and rejects stale output. Generation reads committed inputs and does not require a running backend.

## Project structure

```text
backend/                  Go API, Telegram bot, market synchronization, and migrations
frontend/                 React Telegram Mini App
docs/                     Project documentation
compose.yaml              Local development services
compose.production.yaml   Production services
```

## Production

[`compose.production.yaml`](compose.production.yaml) is a standalone production configuration. Before starting it, provide an `.env` file with production credentials and set `BACKEND_IMAGE` and `FRONTEND_IMAGE` to the container image tags to deploy.

```sh
docker compose -f compose.production.yaml up -d
```

The production frontend listens on `127.0.0.1:8081` by default. Set `WEB_BIND_ADDRESS` to change the bind address, typically when placing the application behind a reverse proxy.
