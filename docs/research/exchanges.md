# Exchanges

Findings about Binance, Bybit, and other exchanges that are hard to find again, for supporting several exchanges. Counts are from 2026-12-30. A finding is confirmed by a real response or by the exchange's site unless it is marked "documented" or "assumed".

## Coin selection

Decided by the owner:

- Take every spot USDT pair and every USDT perpetual of a coin, and the COIN-M perpetuals.
- Leave out tokenized stocks and perpetuals on stocks, ETFs, commodities, and currencies.
- An alert, a strategy, and a favorite belong to one exchange.

Official fields that separate coins from the rest:

| Exchange | Market | Sign of a non-coin |
|---|---|---|
| Binance | spot | undocumented permission group `TRD_GRP_261` in `permissionSets`: tokenized stocks, 131 pairs, no errors |
| Binance | USD-M | `contractType` is `TRADIFI_PERPETUAL`, 258 contracts |
| Bybit | spot, linear | `symbolType` is `xstocks`, `stock`, `ETF`, `commodity`, or `forex`; coins have an empty value, `innovation`, or `adventure`. A stock-like `NIULAIUSDT` is marked `innovation` |

Coins after this filter, stablecoins included:

| | Binance | Bybit |
|---|---|---|
| Spot | 410 | 365 |
| USDT perpetuals | 515 | 498 |
| Either | about 566 | about 576 |
| COIN-M perpetuals | 20 | 18 |

About 490 coins are on both exchanges. On Binance about 155 coins have a USDT perpetual and no spot pair; on Bybit, 207.

## Bot availability on Binance

No official endpoint lists the coins with bots, but the site's own data does. It was compared with the pair selectors of the bot pages while signed out.

| Bot | Source | Rule |
|---|---|---|
| Futures Grid, USD-M and COIN-M | official `GET https://fapi.binance.com/fapi/v1/exchangeInfo`, `GET https://dapi.binance.com/dapi/v1/exchangeInfo` | `status` is `TRADING` and `permissionSets` contains `GRID` |
| Futures DCA, USD-M only | the same | `TRADING` and `DCA` |
| Position Snowball, USD-M only | the same | `TRADING` and `PSB` |
| Spot Grid and Spot DCA | internal `GET https://www.binance.com/bapi/asset/v2/friendly/asset-service/product/get-products` | `g` is `true` |
| Rebalancing | the same | `rb` is `true` |

- `permissionSets` of futures is undocumented. Every trading perpetual has `GRID`; contracts being settled keep it, so the status check is required.
- Spot has no exact rule from official fields. Of 541 trading USDT pairs, 397 have Spot Grid. Without it: 124 of the 131 tokenized stocks; ARK, CVC, and JUP, which have Futures Grid; and BFUSD, BNSOL, EURI, FDUSD, FTT, IQ, KGST, RLUSD, RWUSD, STRAX, TUSD, U, USD1, USDE, USDS, WBETH, and XUSD.
- When a bot is not offered for a pair, the bot page redirects to BTCUSDT. This checks a single pair by hand.
- `get-products` works without cookies, but it is undocumented, its fields may change, `robots.txt` disallows `*/bapi/`, and its content probably depends on the region (local-currency pairs were missing, USDT pairs were not).

## Bot availability on Bybit

No official endpoint lists the coins with bots. The findings come from the site's own requests under `https://www.bybit.com/x-api`, made in a browser while signed out.

| Bot | Rule | Site request |
|---|---|---|
| Futures Grid, Futures Martingale | every trading USDT perpetual (`category=linear`, `contractType=LinearPerpetual`, `quoteCoin=USDT`, `status=Trading`); checked on 112 of 840 contracts, assumed for the rest | per symbol: `GET /contract/v5/fgridbot/get-symbol-ai-params?symbol=X`, `config` is `null` without a bot |
| Futures Combo | the same, except BITO, CYPH, SNDK, SNXX, SOXX, and XAI | `POST /contract/v5/private/fcombobot/get-symbol-list`, body `{}` |
| Spot Grid | 337 of the 365 USDT pairs of coins | `GET /s1/bot/grid/v1/list-symbol-info-v2` |
| DCA | 341 of the 365 | `POST /s1/bot/dca/v1/create-bot-configuration`, body `{}` |

- Coin-margined contracts have no bots on Bybit, so there is no counterpart of the Binance COIN-M Futures Grid.
- Pre-launch perpetuals have no bots.
- Coins without Spot Grid: XTZ, QNT, USDC, BAT, AGLD, ANKR, CAKE, C98, AVA, BOBA, JASMY, WEMIX, BICO, UMA, NEXO, SNX, TEL, LRC, QTUM, MX, FORT, MPLX, KUB, PUMP, CAT, RLUSD, AEDZ, and GRVT. No official field explains them. The 11 tokenized stocks have neither Spot Grid nor DCA.
- The backend cannot poll these lists: `www.bybit.com` answers curl with HTTP 403 from its bot protection.
- The V5 API has bot endpoints (`/v5/grid/validate-input`, `/v5/fgridbot/validate`, and others). The spot check is documented as needing no key, but answers `apiKey is missing`. With a key it was not tested.

## Bot availability on other exchanges

- **OKX:** `GET /api/v5/tradingBot/grid/ai-param` is public and answers per instrument. All 502 spot and 556 swap USDT instruments returned grid parameters.
- **Gate:** has an official bot API without a list of symbols.
- **Bitget, KuCoin:** no official bot API was found.

## Bybit V5 market data compared with Binance spot

| | Binance | Bybit |
|---|---|---|
| Intervals `1h`, `1d`, `1w`, `1M` | same names | `60`, `D`, `W`, `M`; UTC, weeks start on Monday |
| Candle order | oldest first | newest first |
| `start`, `end`, and `limit` together | the oldest candles of the range | the newest candles of the range |
| `start` inside a candle | begins with the next candle | includes the candle that contains it |
| Close time | in the row | absent |
| Trade count, taker volume | present | absent |
| Maximum candles per request | 1000 | 1000, a larger limit is cut silently |
| Error | HTTP 4xx | HTTP 200 with a non-zero `retCode` |
| Delisted spot pair | stays with status `BREAK` | disappears from the list |
| Rate limit | 6000 weight a minute, 429, then 418 | 600 requests per 5 s per IP, then HTTP 403 "access too frequent" for at least 10 minutes (documented) |
| Region block | HTTP 451 (from forum posts) | HTTP 403 for US and mainland China addresses (documented) |

Consequences for the code:

- `loadRange` in `backend/internal/market/marketsync/sync.go` pages forward from the oldest candle. A Bybit adapter must send `end = start + limit × interval` and reverse the rows, otherwise a long gap is filled only at its newest end.
- The trade count must be treated as unavailable, not as 0: strategies read it as `trades`.
- `DeactivateInstrumentsExcept` in `backend/internal/storage/postgres/queries/instruments.sql` has no exchange condition. A second synchronizer would deactivate the coins of the first exchange.
- The linear instruments list returns 500 rows by default; use `limit=1000` or the cursor.
- `api.bytick.com` is the official second host. The regional hosts (`.eu`, `.kz`, `.nl`, and others) list different pairs.

### WebSocket

- One address per market type: `/v5/public/spot`, `/linear`, `/inverse`. Topics look like `kline.60.BTCUSDT`; `confirm` marks a closed candle, 0.3 to 0.7 s after its end.
- The client sends `{"op":"ping"}` every 20 s (documented).
- A spot subscription request takes at most 10 topics (documented). One unknown symbol rejects its whole request.
- Subscribing to an already active topic gets no answer, and the new topics of that request are dropped too.
- Trade identifiers of linear contracts are UUIDs, so they do not fit `TradeID int64`.

## Perpetual contracts

Binance USD-M (`fapi`):

- The budget is 2400 weight a minute, separate from spot and apparently shared with COIN-M (`dapi`). A candle request costs 1 below 100 candles, 2 below 500, 5 up to 1000, and 10 up to the maximum of 1500, so regular syncs must ask for few candles.
- Paging, order, and fields are the same as on spot.
- Only `TRADING` contracts are usable. `SETTLING` ones keep returning flat candles without volume for years.
- Klines come from `wss://fstream.binance.com/market/ws`. The old `/ws` address sends trades but no klines, and reports no error.

Bybit linear:

- Closed contracts return no candles, so their history is lost.
- `deliveryTime` of a perpetual announces its delisting.
- `PreLaunch` contracts are listed only when requested by that status.

`ETHBTC` on Binance and the index contracts `BTCDOM` and `ALL` are perpetuals that are not coins.

### Spot and perpetual prices

Compared on 12 coins over up to 999 closed candles:

- Closes nearly match: the median difference on `1h` is 0.05% for large coins and 0.1 to 0.2% for small ones. Small coins may differ by several percent for hours.
- Wicks do not match: in a crash the lows differ by tens of percent and more, so stop losses and grid levels may trigger on one market only.
- The turnover of a perpetual is typically 3 to 13 times that of spot, so volume rules give different results.
- The same market on two exchanges is close for large coins and differs by up to 1.7% for small ones.

Suggested rule: one chart per coin and exchange, spot when it exists and the perpetual otherwise, labeled with its market.

## Matching a coin across markets and exchanges

There are 643 different coins: 563 on Binance, 572 on Bybit, 492 on both. Neither the ticker nor the CoinGecko ID is enough alone: 27 coins need the ticker and 16 need the ID.

- **Different names of one coin (Binance / Bybit):** `BEAMX` / `BEAM`, `BTTC` / `BTT`, `RAY` and `RAYSOL` / `RAYDIUM`, `NEIRO` / `NEIROCTO`, `LAYER` / `SOLAYER`, `BROCCOLI714` / `BROCCOLI`, `BABY` / `BABY1`, `PUMP` / `PUMPFUN`, `SKYAI` / `SKYAI1`, `PLAY` / `PLAYSOUT`, `ON` / `OROCHI`, `DATAIP` / `DATA`, `牛来` / `NIULAI`, `龙虾` / `LONGXIA`.
- **One name of different assets:** `ON` is Orochi on Binance and a stock on Bybit; `CAT` is a stock on Binance futures and a coin on Bybit spot.
- **Multipliers:** `1000PEPEUSDT` on futures is `PEPEUSDT` on spot. They differ between exchanges: `1000SATS` and `10000SATS`, `TURBO` and `1000TURBO`. The prefix cannot be cut blindly: `1INCH`, `0G`, and `2Z` are real names.
- **Wrong CoinGecko IDs:** Binance futures PUMP is mapped to `pumpbtc-2` and Bybit MON to `mon-protocol`; `1000shib` and `1000bonk` are separate IDs.
- **Prices:** coins with one ID may still differ in price, as INIT did by 20% while its network was halted.

Suggested order: separate coins from stocks; cut a multiplier only when the price confirms it; join by an equal CoinGecko ID; then join by an equal ticker with a price within 10%; keep the result, with manual corrections.

CoinGecko requests:

- Futures with coin IDs take one request per exchange: `/derivatives/exchanges/binance_futures?include_tickers=unexpired` and the same for `bybit`.
- Spot takes 14 pages for `binance` and 5 for `bybit_spot`.

Stablecoins have no official sign on either exchange; CoinGecko's category finds them.

## Go libraries

- **Bybit SDK** (`bybit-exchange/bybit.go.api`): 88 stars; its WebSocket reconnects without subscribing again.
- **CCXT for Go:** 25 MB of source in one package; open issues report ignored request weights.
- **GoCryptoTrader:** drops the closed-candle flag of Bybit klines, and its README says it is not ready for production.

The research suggests our own small interface with one adapter per exchange, and an SDK only as a private detail of an adapter.

## Capacity

Measured on the production server with 541 instruments: an hourly sync takes about 18 s, mostly waiting for our own request limit, and candles take 469 MB. Memory is the first limit: about 1,100 instruments are estimated to fit in 1 GB of RAM, about 1,700 need 2 GB. One chart per coin and exchange gives about 1,140 instruments.
