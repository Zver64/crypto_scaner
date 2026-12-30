# Grid bot rules

How Bybit and Binance calculate the limits of their grid bots, found on 2026-12-30 by comparing the exchanges' own forms with formulas. Our calculator is in `frontend/src/features/instrument-analysis/grid-estimator/`.

## Bybit Spot Grid

The formulas are derived from the replies of the site's form. The minimum investment matched all 25 inputs; the maximum grid count and the lowest upper price matched 24 of 25, each off by one step in the remaining one.

Inputs: `P` is the last price; `tick` is `priceFilter.tickSize` and `lot` is `lotSizeFilter.basePrecision` from the public `/v5/market/instruments-info?category=spot`; the fee `f` is 0.001.

```
step       = floor_tick((hi - lo) / n)
levels     = lo + i*step, i = 0..n          (top = lo + n*step, not hi)
lower      in [0.2*P, 5*P]
upper      in [ceil_tick(lo / (1 - 3*0.0021)), 100*P]
k          = 0.0021 * hi
max grids  = min( floor((hi-lo)/k) - 1,
                  floor((hi-lo) / ((floor(k/tick)+1)*tick)) ), at least 2
qty        = ceil_lot( max( lot*(1-f) / (step/top - (1-(1-f)^2)),
                            1 / (lo*(1-f)) ) )
buys       = levels < P
sells      = levels >= P without the first one
             (if none are >= P, drop the top buy instead)
min invest = qty * (sum(buys) + P*count(sells)) / 0.95, rounded up
profit     = step/(top-step) .. step/lo     (shown without subtracting fees)
```

- Quantity per grid for a given investment: `0.95 * investment / (sum(buys) + P*count(sells))`.
- Real profit of a grid: `sellQty*sellPrice*(1-fee) - buyQty*buyPrice`.
- The minimum order works as 1 USDT, although `minOrderAmt` is 5.
- Grids are arithmetic only.
- The help page (2 to 200 grids, narrower price limits) is out of date.

Examples, `symbol lo hi n P → minimum investment, maximum grids`:

| Input | Result |
|---|---|
| `BTC 45000 55000 20 48819` | 142.5, 85 |
| `BTC 10000 200000 400 48819` | 50124.8, 451 |
| `DOGE 0.04 0.055 30 0.04641` | 35.61479, 125 |
| `WLFI 0.005 0.008 10 0.00673` | 12.94993, 150 |
| `SOL 55 65 70 59.73` | 2668.98, 71 |
| `PEPE 0.000001 0.00001 30 0.000003851` | 105.916548464, 409 |

## Bybit Futures Grid

Unknown: the minimum investment, the quantity per grid, the maximum grid count, and the liquidation price. The server calculates them for signed-in users only. They could be found from the form in a signed-in browser or from `/v5/fgridbot/validate` with an API key.

Known:

- Modes: neutral, long, and short; arithmetic and geometric; USDT cross margin.
- Tick, lot, and minimum order value are in `instruments-info?category=linear`; maintenance margin tiers are in `/v5/market/risk-limit`.
- The maximum leverage of a bot is lower than that of the contract and depends on the coin and the mode (long / neutral / short): BTC 50/100/50, DOGE and WLFI 20/50/20. It comes only from the site.
- The level nearest to the price gets no order, as on Binance.
- The help examples use the taker fee of 0.055% on both sides.

## Binance maintenance margin and leverage

- Official requests: `GET https://fapi.binance.com/fapi/v1/leverageBracket` (USDT-M) and `GET https://dapi.binance.com/dapi/v2/leverageBracket` (COIN-M). Without `symbol` they return all contracts at once.
- Both need an API key and a signature, although the data is not personal. A read-only key is enough. Without a key the reply is error `-2014`.
- In each contract, `brackets` holds the tiers. The tier with `bracket` 1 is the first: `maintMarginRatio` is the maintenance margin rate (0.004 is 0.4%) and `initialLeverage` is the maximum leverage.
- `maintMarginPercent` in the public `exchangeInfo` is not this rate: it is 2.5% for every contract.
- The site loads the same tiers without a key from `POST https://www.binance.com/bapi/futures/v1/friendly/future/common/brackets` with body `{}`. This request is not official.

First tiers of USDT-M coins: BTC 0.4% and 150x, DOGE 0.65% and 75x, WLFI 1% and 10x. Some contracts allow only 3x to 11x.

First-tier rates of the 517 USDT-M contracts on 2026-12-31:

| Rate | Contracts |
|---|---|
| below 1% | 24 |
| 1% | 103 |
| 1.5% to 4% | 298 |
| 5% and higher | 92 |

## Differences between our Binance calculator and the site

Compared on BTC, DOGE, and WLFI for Spot and USDT-M. COIN-M was not compared.

- **Maintenance margin rate:** ours uses the first tier of the coin, as the site does. BTC 45,000 to 55,000, 20 geometric grids, 10x, 1000 USDT, rate 0.4%: short liquidation is 58,889.3 on the site and 58,889.5 in ours; long is 38,112.6 and 38,117.8. Without a Binance API key the backend has no rate, and ours shows no liquidation price.
- **Geometric levels:** the site rounds them down to the tick; ours rounds to the nearest one.
- **Spot minimum investment:** the site uses the last price; ours uses the average price.
- **Futures limits:** ours allows 20x, or 40x for neutral, and no more than the first tier of the coin (WLFI: 10x). Without a Binance API key the limit of the coin is not applied. Ours does not apply the price limits of the contract.

The spot price range, maximum grid counts, spot profit, and USDT-M order quantity match.
