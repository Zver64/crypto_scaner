# Backend

## Architecture

Composition happens only in `cmd/crypto-scanner/app.go`: it builds every dependency, the HTTP handler, and the background services that `lifecycle.go` runs. Add a new background service to that list instead of starting goroutines elsewhere. `app.go` first constructs everything, loading stored configuration where a later constructor needs it, and then subscribes every listener in one place (`Listen`, `On…`); constructors take no callbacks and subscribe to nothing.

This file holds boundaries and invariants; how a mechanism works is described in the comments of its package.

Packages and dependency direction (domain never imports adapters):

- Domain: `market` (instruments, candles, intervals), `market/kline`, `market/trade`, `market/live`, `market/gridlimits`, `market/marketsync` (history sync), `market/perpetuals` (Binance COIN-M perpetual list), `market/retention` (deletes old candles), `indicator` (registry of self-describing modules), `chart`, `closedindicator` (background indicators on closed candles), `analysis`, `markettable`, `scannerindicator`, `strategy` (trading, backtests, monitor), `strategy/language` (compiler of strategy expressions), `users`, `favorites`, `alerts`, `drawings` (shapes users draw on charts), `outbox` (delivery of stored Telegram messages), `marketcap`, `auth`.
- Adapters: `indicator/talib`, `indicator/pivot`, `indicator/candle`, `exchange/binance`, `coingecko`, `storage/postgres` (one `Store`, split into `store_*.go` by aggregate), `httpapi` (transport only), `telegrambot` (the administrator's Add user dialog and the `Notifier` that sends Telegram HTML), `opsnotify` (ERROR records to the administrator), `auth/telegram`.
- Shared helpers: `platform/*` and `telegramhtml` (parts of Telegram HTML notifications).

### Access

- Only `POST /api/v1/auth/session` accepts Telegram init data; everything else uses the opaque session token or an API token (`cst_`). A browser signs in through Telegram OpenID Connect (`auth/telegram.Login`) and gets the same session in the `__Host-session` cookie; a user has at most one session of each of these two kinds (`auth.SessionKind`), and a new one replaces only its own kind; a state-changing request authenticated by that cookie must carry an `Origin` of the requested host (403 `origin_mismatch`). Store only token hashes. API tokens cannot manage API tokens or start history loads (403 `session_required`).
- The administrator is `ADMIN_TELEGRAM_ID`; administrator operations carry `x-access: administrator` in the contract. Users are added only through the administrator's Telegram bot chat.
- The process starts and serves the API while Telegram is unreachable; only a rejected bot token stops it.

### Market data

- Candles are written only by the one loader that `marketsync.Synchronizer` and `marketsync.Extender` share, through the one `marketsync.ObservableStore`. Every write of the latest `market.SyncDepth` candles must notify `OnCandlesChanged`: the in-memory windows of `closedindicator` rely on it.
- Changes travel from their source to subscribers as events; do not poll.
- `market.SyncDepth` (2,000) bounds synchronization and everything live except charts (the OpenAPI and frontend limits mirror it; change them together); a chart has no limit of its own and scrolls back to the oldest stored candle; `market.RetentionDepth` (20,000) bounds history loads and what backtests read. `market/retention` keeps `market.RetentionDepth` candles of coins that are any user's favorite or chosen for any strategy, enabled or not, and `market.SyncDepth` of every other coin. Deeper history comes only from administrator-started history loads. Only `market/retention` and the removal of delisted instruments delete candles.
- Synchronization processes instruments by descending market cap, those without one last. It loads only new candles and gaps; older history up to `market.SyncDepth` is loaded by `marketsync.Synchronizer.Backfill`, one exchange request at a time and only while no synchronization of any interval waits.

### Indicators and charts

- Indicators, chart catalogs, and indicator table columns are configured by the administrator (`scannerindicator`), never in code. Market table static columns live in `cmd/crypto-scanner/tables.go`.
- TA-Lib (`ta-lib.github.io/go`, pure Go) serves every function through one generic adapter generated from the function metadata the library embeds; never write per-indicator adapters. To upgrade, bump the module and run `make generate-backend`; functions a release adds stay in `skippedFunctions` until they are chosen to be offered. Add `indicator/pivot` modules only for calculations TA-Lib cannot do. Client indicator selections go through `Registry.Normalize` before they are compared or stored.
- `closedindicator` calculates in the background only the pairs its subscribers keep; table columns calculate on demand. No per-indicator branches.
- A live chart calculates its whole history (`Implementation.Open`) only when it loads, when stored candles change or have a gap, and when the range or the indicators change. After that the `indicator.Stream` of every module calculates one candle at a time, equal to a calculation over the whole history: a price peeks at the forming candle, and a close adds the closed one. Every drawer reports in `Lookback` how many earlier candles it reads, so a price draws only the end.
- An open chart keeps its oldest candle when others close, also after a long outage, so its calculations keep their start.
- `indicator.Registry.Window` is the one warm-up policy of charts, the tracker, and backtests.
- Charts are streamed only over WebSocket; chart logic belongs in `chart`, `httpapi` only serializes.
- Charts reach clients as drawn shapes (lines, areas, markers, segments), never as raw indicator series. `draw.Default` draws every indicator from its descriptor; one that needs more gets a `chart.Drawer` of its own in `chart/draw`, one file per indicator, registered in `cmd/crypto-scanner/indicators.go`. That is the only place for code about one indicator's drawing: descriptors carry no drawing settings, and `scannerindicator`, `httpapi`, and the frontend never branch on an indicator.
- A drawer returns the same shapes whatever the values, and every point, marker, and segment names the candle that calculated it, so tail updates replace them by that candle. Live and backtest charts draw through the same `Drawers.Draw`; only backtests add `chart.Connectors`.

### Notifications

Messages to users go only through `outbox`: `storage/postgres` stores them in the transaction of the event they announce (`queueMessages`), and the monitors then wake `outbox.Service`. Never call `Notifier.Send` elsewhere. `opsnotify` sends its records itself.

### Strategies

- Strategies are CEL expressions over indicator and candle field calls, such as `rsi("1h")`, compiled only by `strategy/language`, which resolves calls through `indicator.Registry`, never through configured indicators. With every language or spelling change, update `docs/strategy-language.md` and keep `frontend/src/features/strategy-settings/expressions.ts` matching it.
- Trading is one state machine (`Entry.step`, `position.go`) shared by the live monitor and backtests, so they never diverge. Backtests read only stored candles, never the exchange.
- Each strategy evaluates the coins chosen for it; a signal may instead evaluate the administrator's current favorites or every active coin. Otherwise favorites only put a recipient's own coins first, starred, in Telegram strategy messages.

### CLI

`cmd/scanner` talks to the API only through the generated `internal/apiclient` and stays free of cgo and server packages (`deps_test.go`). Commands, flags, help, and completion come from `spf13/cobra`, never hand-written. Never print the token.

## Go conventions

- Declare small interfaces at the consumer. Put every method a consumer needs into its interface; do not detect optional capabilities with runtime type assertions.
- One constructor per type. Pass required dependencies positionally and use an `Options` struct only for genuinely optional settings. Loggers are required: never fall back to `slog.Default()` or a discard logger.
- Background services implement `Run(ctx) error` and own their context. Do not store a context in a struct or create one from `context.Background()` inside a service; pass `ctx` down. Every goroutine or timer a service starts must stop before `Run` returns (use `sync.WaitGroup`; avoid `time.AfterFunc` callbacks that can fire after shutdown). Return `nil` when `ctx` is cancelled, including during startup.
- Calls from HTTP handlers into background services must never block: use non-blocking sends with a safe fallback, and make sure the fallback cannot reorder or drop committed changes.
- Use `platform/backoff` for retry delays and `platform/numeric` to validate floats; do not write new backoff loops or NaN/Inf checks. Normalize symbols with `market.NormalizeSymbol`.
- Latest-candle reads return chronological order (oldest first) through the batch `ListLatestCandles`. Keep that contract in stores and in test fakes.
- `encoding/json` matches keys case-insensitively. When decoding external payloads with keys that differ only in case (Binance sends `e`/`E`, `t`/`T`, `v`/`V`, `q`/`Q`), declare a field for every such key, even an unused one, or one value silently overwrites another.
- Logging: attach the module once with `logger.With("module", …)` or pass a consistent `"module"` value, use the `*Context` variants when a context exists, and log errors as `"error", err`.
- Log at ERROR only failures that break what the administrator relies on (price alerts, strategy signals, market data): recurring ones reach them through Telegram (`opsnotify`), and one marked `logging.Urgent` at its first record. Log other failures at WARN. Log every failure of a retried operation, so its recurrence counts, and its recovery through `logging.Failures` (keyed) or `logging.Failure`, never through a hand-rolled flag or set. A condition that every message or listing repeats is logged once through `Failures.Mark`.
- Wrap errors with `%w`. Reuse sentinel errors such as `market.ErrInstrumentNotFound` instead of defining parallel ones.
- Use builtin `min`/`max`, the `slices` and `maps` packages, and Go 1.23+ timer semantics; `crypto/rand.Read` does not fail.

## HTTP API

- Build error responses with the helpers in `internal/httpapi/errors.go`. The request middleware sets `X-Request-ID` on every response and error bodies carry it as `request_id`; the contract documents the header once, in its description, not on responses. Report unexpected errors with `api.internalError`, which logs the cause; never return a 500 without logging.
- Requests the OpenAPI validator rejects, or whose parameters the generated handlers cannot bind, get `invalid_argument` naming the parameter or body field and the reason (`requestErrorMessage` in `router.go`, the same for every route), never kin-openapi's schema and value dumps. Never repeat the contract's bounds or defaults in handlers: the validator sets parameter defaults.
- Strategy writes and backtests report an invalid strategy as `StrategyInvalid`, whose `details.problems` list every problem of its rules (`strategy.InvalidError`), or the one of its other settings.
- Access is declared only in the contract: every operation secured by `sessionToken` carries `x-access` (`user` or `administrator`), and one that refuses API tokens also carries `x-session-only` with its `session_required` message. `registerSecuredOperations` (`router.go`) registers them from the embedded spec with method-specific patterns, so unsupported methods and unknown paths are rejected before authentication, and fails startup on a missing or unknown `x-access`. The live chart WebSocket is the exception: it is registered by hand and checks access itself (`live_candles.go`).
- `httpapi.New` takes `Dependencies`, all required: it fails when one is nil. Handlers read them through the embedded `Dependencies`. Tests pass the dependencies their routes use through `testDependencies` (`dependencies_test.go`), which fills the others with stubs, and replace authentication through `NewWithAuthentication` in `export_test.go`.
- The instruments of a market universe for a user (`spot`, `coinm_perpetual`, `favorites`) are chosen only by `markettable.Service` (`Analyze`, `Symbols`), never in handlers.

## Storage

- Write SQL in `internal/storage/postgres/queries/` and regenerate. Prefer batch queries (`:batchone`, `unnest` joins) over per-row round trips, and `sqlc.embed` with shared row mappers such as `instrumentFromRow` over repeated field-by-field conversions. Cast computed columns so sqlc generates typed fields.
- Run every transaction through `Store.inTx`, which begins it, binds the queries, rolls back with `context.WithoutCancel(ctx)`, and commits when the function succeeds; never hand-write begin, rollback, or commit.
- Database integration tests run only when `CRYPTO_SCANNER_TEST_DATABASE_URL` points to a disposable empty database and `CRYPTO_SCANNER_TEST_DATABASE_RESET_OK=1` is set. They reset the schema, so never point them at the Compose database. Run them with `make test-db`, which uses the separate `scanner_test` database of the running Compose PostgreSQL and runs one package at a time; the Lefthook `pre-push` hook runs it when pushed commits change `backend/` and fails when the Compose PostgreSQL is not running.

## Testing

- Write tests only where they are really needed: important logic whose breakage would be costly, such as calculations, transformations, validation, branching, edge cases, or regression-prone contracts. Keep them to a minimum. Never write tests for their own sake, to reach a count, or merely because a source file was added or changed, and never write tests that restate configuration, constants, or declarations: a test that repeats what the config says is an anti-pattern.
- Update existing tests as needed to reflect functionality changes. Running existing tests is allowed.
- Do not test static configuration or constants by duplicating their values in assertions. Exercise configuration indirectly through behavioral tests when doing so protects real behavior.

## OpenAPI generation

- `internal/httpapi/openapi/openapi.yaml` is the authoritative HTTP API contract shared by the backend and frontend.
- `internal/httpapi/openapi.gen.go` is generated by `oapi-codegen`. Never edit it manually.
- Generator configuration lives in `internal/httpapi/openapi/oapi-codegen.yaml` (server) and `oapi-codegen-client.yaml` (the CLI client in `internal/apiclient`); the generators are pinned in the `tool` block of `go.mod`.
- After changing the contract or generator configuration, run `make generate-backend` from the repository root.
- When a contract change affects frontend consumers, run `make generate` so both backend bindings and the frontend client are regenerated from the same contract.
- After changing sqlc queries or configuration, run `make generate-sqlc` from the repository root. SQL bindings are committed and must not be edited manually.
- Commit the contract and all resulting generated files together. CI regenerates them and rejects drift.
