---
name: backtest
description: Create and backtest Crypto Scanner strategies (CEL expressions) against stored candle history through the `scanner` CLI. Use when asked to test, backtest, compare, or tune a scanner strategy or buy/sell warning signal on local or production data.
---

# Backtesting strategies with `scanner`

## Read first

- `backend/cmd/scanner/README.md`: commands, backtest execution, signal evaluation, and output.
- `docs/strategy-language.md`: expressions, indicator calls, limits, signals, and exits.
- `scanner help <command>`: exact flags; never guess them.

## Rules

- The user installs the CLI (`make install-cli`) and logs in with a Mini App API token. Never ask for, read, or print the token or `~/.config/scanner/config.json`. Use `scanner profiles` (names and server URLs, no tokens) to select the intended server with `--profile <name>`; never assume production is named `prod`.
- Use `scanner signals` for an indicator, warning, or buy/sell signal; a bearish warning is `--direction short`; `--direction simple` (no expected move) only lists where the signal fired and judges nothing, so it takes no `--window` or `--target-ratio` (the server rejects them). Match `--window` to the claimed horizon. Add exits, take profit, and stop loss only for explicitly requested trading. For a long bot range, take profit is the upper bound and stop loss the lower; for short, reverse them. Short strategies require both.
- Backtests ignore market cap ranges and accept any active coin, not only favorites. Coins read through `Of` must be active coins.
- Only the user enables strategies, in the Mini App.
- Work with stored history. If the user explicitly selects a period or history segment, apply no minimum candle count and do not request a larger sample; report results without generalizing beyond that scope. Otherwise, 2,000 or more stored candles on the signal's interval are sufficient for diagnosis and improvement: do not call this history insufficient or ask for more. Below 2,000, assess how substantial the shortfall is: flag very short history immediately and explain that reliable evaluation needs more; a modest shortfall need not prompt a warning or a request for more history. Continue diagnosis with what is available. Report the actual evaluated period and sample size, distinguishing stored history from candles excluded by indicator warm-up or selected date bounds. Backtests support up to 20,000 stored candles per interval, but only favorites and coins of saved strategies keep more than about 2,000.
- Never run backtests in parallel: only one per machine. For multiple coins, use comma-separated or repeated `--symbol` values; the CLI runs them sequentially under one lock. There is no `--favorites` flag. Multi-coin text shows only per-coin summaries (`--indicators` is ignored); `--json` returns a `status`/`items` envelope with full results/errors. Coin-specific failures continue, global failures stop the queue; any failure exits with 1, so inspect successful results even then.
- Check server execution time after every backtest (`Execution time` / JSON `duration_ms`). Compare on the same server, client, comparable history/periods, and similar load. Mini App timings include chart snapshot preparation; CLI timings do not. If formula growth sharply increases runtime, remove redundant conditions and unnecessarily expensive nested calculations without changing the intended logic; rerun to verify results and runtime.

## Workflow

1. Write the rules with indicator and candle field calls (`scanner vars --filter <text>` lists the configured indicators, but any indicator can be called) and check expressions with `scanner validate`; create, update, and unsaved backtests also report every problem of the rules at once.
2. Test unsaved rules on several coins with `scanner strategies backtest` or `scanner signals backtest`, e.g. `scanner signals backtest --expr 'rsi("1h") > 80' --direction short --symbol BTCUSDT,ETHUSDT,ARBUSDT`. Unconfigured indicators are readable without adding them to the Mini App. `--json` includes all rows and diagnostic expression values at signals; use them to verify the intended pattern. Text shows at most 100 latest trades/signals; for signals, `--indicators` adds current local indicator dependency outputs, distinct from diagnostic reads.
3. Iterate using the diagnosis rules below until the signal meets the user's requirements. Report failure only after at least 50 distinct, backtested and analyzed signal variants; repeated runs of one formula do not count. Keep a brief record of each variant, result, diagnosis, and next change. Do not invent trials or count requests that failed to execute; report execution blockers separately from failure to find a working signal.
4. Save only what works with `create` (always disabled), choosing its coins with `--coin`, `--favorites`, or `--coin-m` (a signal may take `--track-favorites`, following the administrator's favorites as they change, or `--all-coins` instead); tell the user what you saved so they can delete it if needed. Use `scanner backtest --strategy <id>` for saved strategies or signals.

## Diagnosing signals

- Analyze every backtest before choosing the next change; aggregate success rates alone are not a diagnosis. For false or missing signals, rerun the affected coin with `--from`/`--to` around the actual or expected occurrence when more detailed diagnostics are needed; no minimum candle count applies to these diagnostic segments. Retrieve stored candles around the actual or expected occurrence through supported read-only interfaces (verify available commands/endpoints; never invent them). Inspect diagnostic values, pivot chronology, and preceding structure, especially the trend and first versus repeated structural break; identify why the formula fired or failed and correct that cause.
- On available history of 2,000 or more candles outside a user-selected segment, zero or only 1–2 signals indicate a problem in the agent's formula, not insufficient history or mere rarity. Investigate overcomplication, incorrect encoding, and filters suppressing valid setups; a low count is not an excuse to stop.
- Keep every variant faithful to the requested setup. Never merely loosen thresholds to manufacture events or substitute an earlier or different signal to increase the count.

## Judging results

Reject ideas requiring a visual chart check; strategies must be algorithmic. Use the full available history by default; do not split it into development and validation samples. Limit the period only to diagnose a specific actual or missing signal on one coin, or when the user explicitly requests a period. One coin, event, or lucky trade proves nothing. Respect an explicitly requested recent-event scope without claiming general predictive reliability from it.

### Trading strategies

- Long: require an edge over `Buy & Hold`, and over `DCA` for accumulating strategies; net profit alone is insufficient, especially in uptrends. Check max drawdown.
- Short: judge net profit, drawdown, and trade statistics; there are no baselines. Disclose that funding, leverage, and liquidation are ignored.
- Require profit factor above 1 when defined and a win rate that holds across coins with enough closed trades (a few dozen per coin). Profit factor is `null` (`-` in text) without losing trades: distinguish all-winning samples from no closed trades; do not reject solely because it is absent. Open trades affect net profit/drawdown, not closed-trade statistics; a single open trade is not a result.
- For bot ranges, compare take profit versus stop loss exits and candles held to assess entry/range fit.

### Signals

- `--window` counts candles after the signal, not hours; `--target-ratio` sets target distance in ATR(14) stops. Long/short must reach the target before the stop; sideways must avoid both targets throughout the window. Unevaluable signals are not failures.
- For period-limited diagnostics, `--to` limits signal candles, not outcome candles, which may follow the bound; date flags include the whole UTC day.
- A coin passes when the `Successful` share of counted `Signals` (hit rate) is strictly greater than that of `All candles` (noise baseline) for the same evaluated period and evaluation settings. Undefined rates or no counted signals do not constitute success. Report both rates, their difference, and the counted signal count; use median move to target as supporting context, not an additional pass threshold.
- A signal passes a multi-coin test when at least 70% of the full tested coin list pass the per-coin criterion. Report passed/total and the percentage; do not exclude unsuccessful, unevaluable, or failed coins from the denominator. Diagnose execution failures separately.
