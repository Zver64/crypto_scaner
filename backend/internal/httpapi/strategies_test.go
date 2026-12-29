package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/httpapi"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/indicator/pivot"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/logging"
	"crypto-scanner/internal/strategy"

	"github.com/google/uuid"
)

// emptyStats are the statistics of no trades.
const emptyStats = `{"average_bars":null,"average_loss":null,"average_trade":null,"average_win":null,"exit_rule_exits":0,"profit_factor":null,"stop_loss_exits":0,"take_profit_exits":0,"trade_count":0,"win_rate":null}`

func TestBacktestStrategyIsAdministratorOnlyAndMapsMissingResources(t *testing.T) {
	alert := time.Date(2026, 3, 2, 5, 0, 0, 0, time.UTC)
	strategies := &backtestStrategies{result: strategy.Backtest{
		Interval: market.IntervalHour, Symbol: "BTCUSDT", Direction: strategy.DirectionLong, From: alert.Add(-5 * time.Hour), To: alert.Add(5 * time.Hour),
		Trades: []strategy.Trade{{
			EntryTime: alert.Add(time.Hour), EntryPrice: 100, ExitTime: alert.Add(2 * time.Hour), ExitPrice: 110, Buys: 1, Return: 0.098,
			Fills:      []strategy.Fill{{Signal: alert, Time: alert.Add(time.Hour), Price: 100, Values: map[string]float64{"h_close": 99}}},
			TakeProfit: 110, Reason: strategy.ExitTakeProfit, ExitSignal: alert.Add(2 * time.Hour),
		}},
		Skipped: 2, NetProfit: 0.098, Equity: []strategy.EquityPoint{{Time: alert.Add(2 * time.Hour), Equity: 1.098}},
		Stats:      strategy.TradeStats{Count: 1, WinRate: new(1.0), AverageTrade: new(0.098), AverageWin: new(0.098)},
		BuyAndHold: new(0.05), DCA: new(0.03),
	}}
	handler := newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{
		Readiness: readinessStub{}, Analysis: unavailableAnalysis{}, Authenticator: roleAuthenticator{}, Strategies: strategies,
	}, httpapi.Options{})
	saved := func(n byte, symbol, rest string) string {
		return `{"strategy":{"kind":"saved","id":"` + strategyID(n).String() + `"},"symbol":"` + symbol + `"` + rest + `}`
	}
	for _, test := range []struct {
		name   string
		token  string
		target string
		status int
		code   string
		// body is the exact response of an empty history.
		body string
	}{
		{name: "user", token: "user", target: saved(1, "btcusdt", ""), status: http.StatusForbidden, code: "administrator_required"},
		{name: "unknown strategy", token: "admin", target: saved(2, "BTCUSDT", ""), status: http.StatusNotFound, code: "strategy_not_found"},
		{name: "unknown symbol", token: "admin", target: saved(1, "ETHUSDT", ""), status: http.StatusNotFound, code: "symbol_not_found"},
		{name: "too heavy", token: "admin", target: saved(5, "BTCUSDT", ""), status: http.StatusServiceUnavailable, code: "backtest_too_heavy"},
		{name: "busy", token: "admin", target: saved(6, "BTCUSDT", ""), status: http.StatusTooManyRequests, code: "backtest_busy"},
		{name: "administrator", token: "admin", target: saved(1, "btcusdt", `,"chart":true,"from":"2026-03-02T03:00:00+02:00"`), status: http.StatusOK},
		{
			name: "empty history", token: "admin", target: saved(3, "BTCUSDT", ""), status: http.StatusOK,
			body: `{"baselines":{"buy_and_hold":null,"dca":null},"charts":[],"direction":"short","equity":[],"fee":0.001,"from":null,"indicator_columns":[],"interval":"1h",` +
				`"signal":null,"skipped_alerts":0,"summary":{"max_drawdown":0,"net_profit":0,"stats":` + emptyStats + `},"symbol":"BTCUSDT","to":null,"trades":[]}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/strategy-backtests", strings.NewReader(test.target))
			request.Header.Set("Authorization", "Bearer "+test.token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if test.code != "" {
				assertErrorCode(t, response, test.code)
				return
			}
			assertBacktestDuration(t, response)
			if test.body != "" {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(response.Body.Bytes(), &fields); err != nil {
					t.Fatal(err)
				}
				delete(fields, "duration_ms")
				withoutDuration, err := json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
				if got := string(withoutDuration); got != test.body {
					t.Fatalf("body = %s, want %s", got, test.body)
				}
				return
			}
			var body httpapi.StrategyBacktest
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			replayed := strategies.result
			if body.Interval != httpapi.CandleInterval(market.IntervalHour) || body.From == nil || !body.From.Equal(replayed.From) || body.To == nil || !body.To.Equal(replayed.To) ||
				strategies.symbol != "BTCUSDT" || !strategies.withChart || body.Fee != strategy.BacktestFee || body.SkippedAlerts != 2 ||
				!strategies.from.Equal(alert.Add(-4*time.Hour)) || strategies.from.Location() != time.UTC || !strategies.to.IsZero() ||
				len(body.Trades) != 1 || body.Trades[0].ExitPrice != 110 || body.Trades[0].Buys != 1 || body.Trades[0].Open || body.Trades[0].NetReturn != 0.098 ||
				*body.Trades[0].TakeProfit != 110 || body.Trades[0].StopLoss != nil || *body.Trades[0].ExitReason != httpapi.BacktestTradeExitReasonTakeProfit ||
				len(body.Trades[0].Fills) != 1 || body.Trades[0].Fills[0].Values["h_close"] != 99 || len(body.Trades[0].ExitValues) != 0 ||
				len(body.Equity) != 1 || body.Equity[0].Equity != 1.098 ||
				body.Summary.NetProfit != 0.098 || body.Summary.Stats.TradeCount != 1 || body.Summary.Stats.AverageLoss != nil || *body.Summary.Stats.WinRate != 1 ||
				*body.Baselines.BuyAndHold != 0.05 || *body.Baselines.Dca != 0.03 {
				t.Fatalf("body = %s, symbol = %s", response.Body.String(), strategies.symbol)
			}
		})
	}
}

// A draft is backtested from its body as it is, also with an API token.
func TestBacktestStrategyDraftPassesTheBodyAndMapsFailures(t *testing.T) {
	strategies := &backtestStrategies{result: strategy.Backtest{Interval: market.IntervalHour, Symbol: "BTCUSDT", Direction: strategy.DirectionSideways}}
	handler := newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{
		Readiness: readinessStub{}, Analysis: unavailableAnalysis{}, Authenticator: roleAuthenticator{}, Strategies: strategies,
	}, httpapi.Options{})
	draft := func(expression, rest string) string {
		return `{"strategy":{"kind":"draft","rules":{"expression":"` + expression + `","signal":true,"direction":"sideways","exit_expression":"","take_profit_expression":"","stop_loss_expression":"","target_ratio":3,"window":12}},"symbol":"btcusdt"` + rest + `}`
	}
	for _, test := range []struct {
		name   string
		token  string
		body   string
		status int
		code   string
	}{
		{name: "user", token: "user", body: draft("h_close > 1", ""), status: http.StatusForbidden, code: "administrator_required"},
		{name: "unknown field", token: "admin", body: draft("h_close > 1", `,"name":"Draft"`), status: http.StatusBadRequest, code: "invalid_argument"},
		{name: "saved with rules", token: "admin", body: `{"strategy":{"kind":"saved","id":"` + strategyID(1).String() + `","rules":{}},"symbol":"btcusdt"}`, status: http.StatusBadRequest, code: "invalid_argument"},
		{name: "unknown kind", token: "admin", body: `{"strategy":{"kind":"stored","id":"` + strategyID(1).String() + `"},"symbol":"btcusdt"}`, status: http.StatusBadRequest, code: "invalid_argument"},
		{name: "no strategy", token: "admin", body: `{"symbol":"btcusdt"}`, status: http.StatusBadRequest, code: "invalid_argument"},
		{name: "invalid", token: "admin", body: draft("invalid", ""), status: http.StatusBadRequest, code: "invalid_argument"},
		{name: "busy", token: "admin", body: draft("busy", ""), status: http.StatusTooManyRequests, code: "backtest_busy"},
		{name: "too heavy", token: "admin", body: draft("heavy", ""), status: http.StatusServiceUnavailable, code: "backtest_too_heavy"},
		{name: "whole numbers with a fraction or an exponent", token: "admin", body: strings.NewReplacer(`"target_ratio":3`, `"target_ratio":3.0`, `"window":12`, `"window":1.2e1`).Replace(draft("h_close > 1", `,"chart":true,"to":"2026-03-02T01:00:00Z"`)), status: http.StatusOK},
		{name: "api token", token: "program", body: draft("h_close > 1", `,"chart":true,"to":"2026-03-02T03:00:00+02:00"`), status: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/strategy-backtests", strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer "+test.token)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if test.code != "" {
				assertErrorCode(t, response, test.code)
				if test.name == "invalid" {
					assertProblems(t, response, "unknown variable", "unknown output")
				}
				return
			}
			assertBacktestDuration(t, response)
			want := strategy.Strategy{Signal: true, Direction: strategy.DirectionSideways, Expression: "h_close > 1", TargetRatio: 3, Window: 12}
			if !reflect.DeepEqual(strategies.draft, want) || !strategies.withChart || strategies.symbol != "BTCUSDT" || !strategies.from.IsZero() ||
				!strategies.to.Equal(time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC)) || strategies.to.Location() != time.UTC {
				t.Fatalf("draft = %+v, symbol %s, from %v, to %v", strategies.draft, strategies.symbol, strategies.from, strategies.to)
			}
		})
	}
}

// backtestStrategies knows strategy 1 and the coin BTCUSDT; strategy 3 has no
// history, strategy 5 runs out of time, and strategy 6 finds no free slot.
// Drafts fail by their expression: invalid, heavy, or busy.
type backtestStrategies struct {
	httpapi.Strategies
	result    strategy.Backtest
	draft     strategy.Strategy
	symbol    string
	from, to  time.Time
	withChart bool
}

func (strategies *backtestStrategies) BacktestDraft(_ context.Context, item strategy.Strategy, symbol string, from, to time.Time, withChart bool) (strategy.Backtest, error) {
	strategies.withChart = withChart
	strategies.draft, strategies.symbol, strategies.from, strategies.to = item, market.NormalizeSymbol(symbol), from, to
	switch item.Expression {
	case "invalid":
		return strategy.Backtest{}, &strategy.InvalidError{Problems: []string{"unknown variable", "unknown output"}}
	case "heavy":
		return strategy.Backtest{}, fmt.Errorf("replay: %w", context.DeadlineExceeded)
	case "busy":
		return strategy.Backtest{}, strategy.ErrBacktestBusy
	}
	return strategies.result, nil
}

func (strategies *backtestStrategies) Backtest(_ context.Context, id uuid.UUID, symbol string, from, to time.Time, withChart bool) (strategy.Backtest, error) {
	symbol = market.NormalizeSymbol(symbol)
	strategies.withChart = withChart
	strategies.symbol, strategies.from, strategies.to = symbol, from, to
	switch {
	case id == strategyID(5):
		return strategy.Backtest{}, fmt.Errorf("replay: %w", context.DeadlineExceeded)
	case id == strategyID(6):
		return strategy.Backtest{}, strategy.ErrBacktestBusy
	case id == strategyID(3):
		return strategy.Backtest{Interval: market.IntervalHour, Symbol: symbol, Direction: strategy.DirectionShort}, nil
	case id != strategyID(1):
		return strategy.Backtest{}, strategy.ErrNotFound
	case symbol != "BTCUSDT":
		return strategy.Backtest{}, market.ErrInstrumentNotFound
	}
	return strategies.result, nil
}

// strategyID is the id of the nth test strategy.
func strategyID(n byte) uuid.UUID { return uuid.UUID{15: n} }

// roleAuthenticator authenticates the token "admin" as the administrator, "user"
// as another user, and "program" as the administrator's API token.
type roleAuthenticator struct{}

func (roleAuthenticator) Authenticate(_ context.Context, token string) (auth.User, error) {
	switch token {
	case "admin":
		return auth.User{ID: 1, TelegramID: 1, Administrator: true}, nil
	case "user":
		return auth.User{ID: 2, TelegramID: 2}, nil
	case "program":
		return auth.User{ID: 1, TelegramID: 1, Administrator: true, APIToken: true}, nil
	}
	return auth.User{}, auth.ErrUnauthenticated
}

// Both endpoints report server execution time, even for empty history.
func assertBacktestDuration(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	var body struct {
		DurationMs *float64 `json:"duration_ms"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.DurationMs == nil || *body.DurationMs < 0 {
		t.Fatalf("missing or negative execution time: %s", response.Body.String())
	}
}

func assertErrorCode(t *testing.T, response *httptest.ResponseRecorder, code string) {
	t.Helper()
	var body httpapi.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || string(body.Error.Code) != code {
		t.Fatalf("error = %s, want %s", response.Body.String(), code)
	}
}

// assertProblems checks the problems an invalid strategy is reported with.
func assertProblems(t *testing.T, response *httptest.ResponseRecorder, problems ...string) {
	t.Helper()
	var body httpapi.StrategyInvalidResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Details == nil || !reflect.DeepEqual(body.Error.Details.Problems, problems) {
		t.Fatalf("error = %s, want problems %q", response.Body.String(), problems)
	}
}

// A request the contract rejects names the parameter or body field and why,
// without kin-openapi's schema and value dumps.
func TestContractViolationsNameTheirField(t *testing.T) {
	handler := newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{
		Readiness: readinessStub{}, Analysis: unavailableAnalysis{}, Authenticator: roleAuthenticator{}, Strategies: &backtestStrategies{},
	}, httpapi.Options{})
	backtest := func(strategy, rest string) string {
		return `{"strategy":` + strategy + `,"symbol":"BTCUSDT"` + rest + `}`
	}
	saved := `{"kind":"saved","id":"` + strategyID(1).String() + `"}`
	market := func(criterion string) string { return `{"criteria":[` + criterion + `]}` }
	for _, test := range []struct {
		name, method, target, body, want string
	}{
		{name: "path pattern", method: http.MethodGet, target: "/api/v1/admin/strategies/not-a-uuid", want: `Invalid path parameter "strategy_id": invalid format`},
		{name: "body pattern", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: `{"strategy":` + saved + `,"symbol":"BTC/USDT"}`, want: `Invalid request body field "symbol": invalid format`},
		{name: "alert target", method: http.MethodPost, target: "/api/v1/instruments/BTCUSDT/alerts", body: `{"target":"abc"}`, want: `Invalid request body field "target": invalid format`},
		{name: "history load symbol", method: http.MethodPost, target: "/api/v1/admin/candle-history-loads", body: `{"symbols":["BTC/USDT"],"intervals":["1h"],"depth":3000}`, want: `Invalid request body field "symbols/0": invalid format`},
		{name: "saved strategy id", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: backtest(`{"kind":"saved","id":"1"}`, ""), want: `Invalid request body field "strategy/id": invalid format`},
		{name: "date without time", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: backtest(saved, `,"from":"2026-02-20"`), want: `Invalid request body field "from": invalid format`},
		{name: "impossible date", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: backtest(saved, `,"to":"2026-02-30T00:00:00Z"`), want: `Invalid request body field "to": invalid format`},
		{name: "bound of a criterion", method: http.MethodPost, target: "/api/v1/analysis/market", body: market(`{"key":"daily","name":"volatility","label":"Daily","parameters":{"unit":"days","period":0,"percentile":50,"minimum_range_percent":0}}`), want: `Invalid request body field "criteria/0/parameters/period": number must be at least 1`},
		{name: "fraction", method: http.MethodPost, target: "/api/v1/analysis/market", body: market(`{"key":"daily","name":"volatility","label":"Daily","parameters":{"unit":"days","period":2.5,"percentile":50,"minimum_range_percent":0}}`), want: `Invalid request body field "criteria/0/parameters/period": value must be an integer`},
		{name: "unknown criterion", method: http.MethodPost, target: "/api/v1/analysis/market", body: market(`{"key":"daily","name":"volume","label":"Daily","parameters":{}}`), want: `Invalid request body field "criteria/0/name": discriminator property "name" has invalid value`},
		{name: "unknown kind", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: backtest(`{"kind":"stored"}`, ""), want: `Invalid request body field "strategy/kind": discriminator property "kind" has invalid value`},
		{name: "missing kind", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: backtest(`{}`, ""), want: `Invalid request body field "strategy/kind": input does not contain the discriminator property "kind"`},
		{name: "key in another case", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: backtest(saved, `,"Chart":1`), want: `Invalid request body: property "Chart" is unsupported`},
		{name: "length", method: http.MethodPost, target: "/api/v1/admin/strategies", body: `{"name":"","message":""}`, want: `Invalid request body field "name": minimum string length is 1`},
		{name: "long reason", method: http.MethodPost, target: "/api/v1/admin/strategy-backtests", body: `{"` + strings.Repeat("x", 1000) + `":1}`, want: `Invalid request body: property "` + strings.Repeat("x", 190) + "…"},
		{name: "oversized body", method: http.MethodPost, target: "/api/v1/analysis/market", body: strings.Repeat(" ", 1<<20+1), want: "Invalid request body: must not exceed 1048576 bytes"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.target, strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer admin")
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			var body httpapi.ErrorResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusBadRequest || body.Error.Code != "invalid_argument" ||
				body.Error.Message != test.want {
				t.Fatalf("status = %d, body = %s, want message %q", response.Code, response.Body.String(), test.want)
			}
		})
	}
}

// The catalog describes indicator types as calls write them: a source stays
// a source whose named choices keep their names, and sparse outputs are
// marked.
func TestStrategyCatalogDescribesIndicatorTypesAsCallsWriteThem(t *testing.T) {
	maType := indicator.ParameterDescriptor{Key: "matype", Title: "MA type", Kind: indicator.ParameterChoice, Choices: []indicator.Choice{{Value: 0, Title: "SMA"}, {Value: 1, Title: "EMA"}}}
	strategies := &catalogStrategies{catalog: strategy.Catalog{IndicatorTypes: []indicator.Descriptor{
		{Type: "ma", Title: "Moving Average", Parameters: []indicator.ParameterDescriptor{maType}, Outputs: []indicator.OutputDescriptor{{Name: "real"}}},
		pivot.New().Describe(),
	}}}
	handler := newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{
		Readiness: readinessStub{}, Analysis: unavailableAnalysis{}, Authenticator: roleAuthenticator{}, Strategies: strategies,
	}, httpapi.Options{})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/strategy-catalog", nil)
	request.Header.Set("Authorization", "Bearer admin")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body httpapi.StrategyCatalog
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.IndicatorTypes) != 2 {
		t.Fatalf("indicator types = %+v", body.IndicatorTypes)
	}
	choice := body.IndicatorTypes[0].Parameters[0]
	if choice.Kind != httpapi.Choice || choice.Choices == nil || (*choice.Choices)[1].Name != nil || (*choice.Choices)[1].Title != "EMA" || choice.Minimum != nil {
		t.Fatalf("choice parameter = %+v", choice)
	}
	pivots := body.IndicatorTypes[1]
	source := pivots.Parameters[len(pivots.Parameters)-1]
	if source.Kind != httpapi.Source || source.Choices == nil {
		t.Fatalf("source parameter = %+v", source)
	}
	var names []string
	for _, choice := range *source.Choices {
		if choice.Name == nil {
			names = append(names, "")
			continue
		}
		names = append(names, *choice.Name)
	}
	if want := append([]string{""}, indicator.CandleFields...); !reflect.DeepEqual(names, want) {
		t.Fatalf("source choice names = %q, want %q", names, want)
	}
	if !reflect.DeepEqual(pivots.Outputs, []httpapi.IndicatorOutput{{Name: "high", Sparse: true}, {Name: "low", Sparse: true}}) {
		t.Fatalf("outputs = %+v", pivots.Outputs)
	}
	if pivots.Parameters[0].Kind != httpapi.Integer || pivots.Parameters[0].Minimum == nil || pivots.Parameters[0].Maximum == nil {
		t.Fatalf("integer parameter = %+v", pivots.Parameters[0])
	}
}

// catalogStrategies serves catalog.
type catalogStrategies struct {
	httpapi.Strategies
	catalog strategy.Catalog
}

func (strategies *catalogStrategies) Catalog() (strategy.Catalog, error) {
	return strategies.catalog, nil
}
