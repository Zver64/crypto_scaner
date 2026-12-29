package binance_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"crypto-scanner/internal/exchange/binance"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/marketsync"

	"golang.org/x/time/rate"
)

var _ marketsync.Exchange = (*binance.Exchange)(nil)

var discardLogger = slog.New(slog.DiscardHandler)

func TestExchangeListInstrumentsMapsCompleteSpotUSDTSnapshot(t *testing.T) {
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/api/v3/exchangeInfo" {
			t.Errorf("path = %q, want /api/v3/exchangeInfo", request.URL.Path)
		}
		if got := request.URL.Query().Get("permissions"); got != "SPOT" {
			t.Errorf("permissions = %q, want SPOT", got)
		}
		body := `{
			"timezone":"UTC",
			"symbols":[
				{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"],"isSpotTradingAllowed":true},
				{"symbol":"ETHUSDT","status":"BREAK","baseAsset":"ETH","quoteAsset":"USDT","permissionSets":[["SPOT","MARGIN"]],"isSpotTradingAllowed":false},
				{"symbol":"BTCEUR","status":"TRADING","baseAsset":"BTC","quoteAsset":"EUR","permissions":["SPOT"],"isSpotTradingAllowed":true},
				{"symbol":"FUTUSDT","status":"TRADING","baseAsset":"FUT","quoteAsset":"USDT","permissions":["MARGIN"],"isSpotTradingAllowed":false}
			]
		}`
		return jsonResponse(body), nil
	})}

	exchange := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient})
	got, err := exchange.ListInstruments(context.Background())
	if err != nil {
		t.Fatalf("ListInstruments() error = %v", err)
	}
	want := []market.Instrument{
		{Symbol: "BTCUSDT", BaseAsset: "BTC", QuoteAsset: "USDT", Status: "TRADING", Active: true},
		{Symbol: "ETHUSDT", BaseAsset: "ETH", QuoteAsset: "USDT", Status: "BREAK", Active: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListInstruments() = %#v, want %#v", got, want)
	}
}

func TestExchangeListInstrumentsRejectsIncompleteSnapshot(t *testing.T) {
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(`{"timezone":"UTC","symbols":[]}`), nil
	})}

	if _, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListInstruments(context.Background()); err == nil {
		t.Fatal("ListInstruments() accepted an empty discovery snapshot")
	}
}

func TestExchangeListInstrumentsRejectsSnapshotContainingMalformedEntry(t *testing.T) {
	tests := map[string]string{
		"missing required field before eligibility filtering": `{
			"symbols":[
				{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]},
				{"symbol":"BTCEUR","status":"TRADING","baseAsset":"","quoteAsset":"EUR","permissions":["SPOT"]}
			]
		}`,
		"ambiguous USDT permission metadata": `{
			"symbols":[
				{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]},
				{"symbol":"MAYBEUSDT","status":"BREAK","baseAsset":"MAYBE","quoteAsset":"USDT"}
			]
		}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return jsonResponse(body), nil
			})}
			if _, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListInstruments(context.Background()); err == nil {
				t.Fatal("ListInstruments() accepted a partially malformed discovery snapshot")
			}
		})
	}
}

func TestExchangeListInstrumentsMapsEveryKnownInactiveStatus(t *testing.T) {
	body := `{
		"symbols":[
			{"symbol":"PREUSDT","status":"PRE_TRADING","baseAsset":"PRE","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"POSTUSDT","status":"POST_TRADING","baseAsset":"POST","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"ENDUSDT","status":"END_OF_DAY","baseAsset":"END","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"HALTUSDT","status":"HALT","baseAsset":"HALT","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"AUCTIONUSDT","status":"AUCTION_MATCH","baseAsset":"AUCTION","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"BREAKUSDT","status":"BREAK","baseAsset":"BREAK","quoteAsset":"USDT","permissions":["SPOT"]}
		]
	}`
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(body), nil
	})}

	got, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListInstruments(context.Background())
	if err != nil {
		t.Fatalf("ListInstruments() error = %v", err)
	}
	wantStatuses := []string{"PRE_TRADING", "POST_TRADING", "END_OF_DAY", "HALT", "AUCTION_MATCH", "BREAK"}
	if len(got) != len(wantStatuses) {
		t.Fatalf("ListInstruments() = %#v, want %d known inactive instruments", got, len(wantStatuses))
	}
	for index, status := range wantStatuses {
		if got[index].Status != status || got[index].Active {
			t.Fatalf("instrument %d = %#v, want inactive status %q", index, got[index], status)
		}
	}
}

func TestExchangeListInstrumentsKeepsUnknownStatusInactiveAndWarnsOnce(t *testing.T) {
	body := `{
		"symbols":[
			{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"TYPOUSDT","status":"TRAIDNG","baseAsset":"TYPO","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"NEXTUSDT","status":"TRAIDNG","baseAsset":"NEXT","quoteAsset":"USDT","permissions":["SPOT"]}
		]
	}`
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(body), nil
	})}
	var logs bytes.Buffer
	exchange := binance.New(slog.New(slog.NewTextHandler(&logs, nil)), binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient})

	for range 2 {
		items, err := exchange.ListInstruments(context.Background())
		if err != nil || len(items) != 3 || !items[0].Active || items[1].Active || items[2].Active {
			t.Fatalf("ListInstruments() = %#v, %v; want TRADING active and unknown statuses inactive", items, err)
		}
	}
	if warnings := strings.Count(logs.String(), "level=WARN"); warnings != 1 {
		t.Fatalf("warnings = %d, want 1 per unknown status:\n%s", warnings, logs.String())
	}
}

func TestExchangeListInstrumentsIgnoresUnknownStatusOfIneligibleSymbols(t *testing.T) {
	body := `{
		"symbols":[
			{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]},
			{"symbol":"BTCEUR","status":"NEW_STATUS","baseAsset":"BTC","quoteAsset":"EUR","permissions":["SPOT"]}
		]
	}`
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(body), nil
	})}

	items, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListInstruments(context.Background())
	if err != nil || len(items) != 1 || items[0].Symbol != "BTCUSDT" {
		t.Fatalf("ListInstruments() = %#v, %v; want only BTCUSDT", items, err)
	}
}

func TestExchangeListClosedCandlesRequestsLatestDailyHistoryAndMapsValues(t *testing.T) {
	cutoff := time.Date(2026, time.August, 5, 0, 0, 30, 0, time.UTC)
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/api/v3/klines" {
			t.Errorf("path = %q, want /api/v3/klines", request.URL.Path)
		}
		query := request.URL.Query()
		if query.Get("symbol") != "BTCUSDT" || query.Get("interval") != "1d" || query.Get("limit") != "30" {
			t.Errorf("query = %q, want BTCUSDT daily limit 30", query.Encode())
		}
		if got := query.Get("endTime"); got != "1785887999999" {
			t.Errorf("endTime = %q, want last millisecond before current UTC day", got)
		}
		return jsonResponse(`[[1785801600000,"114325.12345678","115000.87654321","112900.00000001","113750.99999999","1234.56789012",1785887999999,"140000000.12345678",98765,"600.1","68000000.2","0"]]`), nil
	})}

	got, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListClosedCandles(context.Background(), market.CandleRequest{
		Symbol: "BTCUSDT", Interval: "1d", Limit: 30, ClosedBefore: cutoff,
	})
	if err != nil {
		t.Fatalf("ListClosedCandles() error = %v", err)
	}
	want := []market.Candle{{
		Interval: "1d", OpenTime: time.Date(2026, time.August, 4, 0, 0, 0, 0, time.UTC),
		CloseTime: time.Date(2026, time.August, 4, 23, 59, 59, 999000000, time.UTC),
		Open:      114325.12345678, High: 115000.87654321, Low: 112900.00000001, Close: 113750.99999999,
		Volume: 1234.56789012, QuoteAssetVolume: 140000000.12345678, TradeCount: 98765,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListClosedCandles() = %#v, want %#v", got, want)
	}
}

func TestExchangeListClosedCandlesRequestsLatestHourlyHistoryAtHourBoundary(t *testing.T) {
	cutoff := time.Date(2026, time.August, 5, 5, 0, 30, 0, time.UTC)
	boundary := time.Date(2026, time.August, 5, 5, 0, 0, 0, time.UTC)
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		query := request.URL.Query()
		if query.Get("symbol") != "BTCUSDT" || query.Get("interval") != "1h" || query.Get("limit") != "60" {
			t.Errorf("query = %q, want BTCUSDT hourly limit 60", query.Encode())
		}
		wantEnd := strconv.FormatInt(boundary.UnixMilli()-1, 10)
		if got := query.Get("endTime"); got != wantEnd {
			t.Errorf("endTime = %q, want %q", got, wantEnd)
		}
		return jsonResponse(`[]`), nil
	})}

	_, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListClosedCandles(context.Background(), market.CandleRequest{
		Symbol: "BTCUSDT", Interval: "1h", Limit: 60, ClosedBefore: cutoff,
	})
	if err != nil {
		t.Fatalf("ListClosedCandles() error = %v", err)
	}
}

func TestExchangeListClosedCandlesUsesUTCWeeklyAndMonthlyBoundaries(t *testing.T) {
	tests := []struct {
		interval market.CandleInterval
		cutoff   time.Time
		boundary time.Time
	}{
		{market.IntervalWeek, time.Date(2026, time.August, 5, 12, 0, 0, 0, time.UTC), time.Date(2026, time.August, 3, 0, 0, 0, 0, time.UTC)},
		{market.IntervalMonth, time.Date(2026, time.August, 31, 12, 0, 0, 0, time.UTC), time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, test := range tests {
		t.Run(string(test.interval), func(t *testing.T) {
			httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				query := request.URL.Query()
				if query.Get("interval") != string(test.interval) {
					t.Errorf("interval = %q", query.Get("interval"))
				}
				wantEnd := strconv.FormatInt(test.boundary.UnixMilli()-1, 10)
				if got := query.Get("endTime"); got != wantEnd {
					t.Errorf("endTime = %q, want %q", got, wantEnd)
				}
				return jsonResponse(`[]`), nil
			})}
			_, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListClosedCandles(context.Background(), market.CandleRequest{
				Symbol: "BTCUSDT", Interval: test.interval, Limit: 1000, ClosedBefore: test.cutoff,
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestExchangeListClosedCandlesExcludesFormingCandleAndAcceptsShortHistory(t *testing.T) {
	cutoff := time.Date(2026, time.August, 5, 0, 0, 30, 0, time.UTC)
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(`[
			[1785801600000,"1","2","0.5","1.5","10",1785887999999,"15",3,"0","0","0"],
			[1785888000000,"1.5","2.5","1","2","20",1785974399999,"40",4,"0","0","0"]
		]`), nil
	})}

	got, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListClosedCandles(context.Background(), market.CandleRequest{
		Symbol: "NEWUSDT", Interval: "1d", Limit: 30, ClosedBefore: cutoff,
	})
	if err != nil {
		t.Fatalf("ListClosedCandles() error = %v", err)
	}
	if len(got) != 1 || got[0].OpenTime != time.Date(2026, time.August, 4, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("ListClosedCandles() = %#v, want only the available closed candle", got)
	}
}

func TestExchangeListClosedCandlesStartsAfterLatestStoredOpenTime(t *testing.T) {
	latest := time.Date(2026, time.August, 2, 0, 0, 0, 0, time.UTC)
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if got := request.URL.Query().Get("startTime"); got != "1785628800001" {
			t.Errorf("startTime = %q, want one millisecond after latest open time", got)
		}
		return jsonResponse(`[]`), nil
	})}

	_, err := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient}).ListClosedCandles(context.Background(), market.CandleRequest{
		Symbol: "BTCUSDT", Interval: "1d", Limit: 1000,
		ClosedBefore: time.Date(2026, time.August, 5, 0, 0, 30, 0, time.UTC), AfterOpenTime: &latest,
	})
	if err != nil {
		t.Fatalf("ListClosedCandles() error = %v", err)
	}
}

func TestExchangeHistoryRepairLimiterAppliesToEveryRetryAttempt(t *testing.T) {
	calls := 0
	repairLimiter := rate.NewLimiter(rate.Limit(20), 1)
	exchange := binance.New(discardLogger, binance.Options{
		BaseURL: "https://fixture.invalid", RetryAttempts: 2, RetryBaseDelay: time.Millisecond,
		Limiter: rate.NewLimiter(rate.Inf, 1), HistoryRepairLimiter: repairLimiter,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return statusResponse(http.StatusInternalServerError, `{"code":-1,"msg":"temporary"}`), nil
			}
			return jsonResponse(`[]`), nil
		})},
	})
	started := time.Now()
	_, err := exchange.ListClosedCandles(context.Background(), market.CandleRequest{
		Symbol: "BTCUSDT", Interval: market.IntervalDay, Limit: 10,
		ClosedBefore: time.Date(2026, time.August, 5, 0, 0, 0, 0, time.UTC), HistoryRepair: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || time.Since(started) < 40*time.Millisecond {
		t.Fatalf("repair retries = %d in %s, want every HTTP attempt rate-limited without burst", calls, time.Since(started))
	}
}

func TestExchangeRetriesServerFailuresButNotPermanentClientFailures(t *testing.T) {
	t.Run("server failure", func(t *testing.T) {
		calls := 0
		exchange := binance.New(discardLogger, binance.Options{
			BaseURL: "https://fixture.invalid", RetryAttempts: 3, RetryBaseDelay: time.Millisecond,
			Limiter: rate.NewLimiter(rate.Inf, 1), HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				if calls < 3 {
					return statusResponse(http.StatusInternalServerError, `{"code":-1,"msg":"temporary"}`), nil
				}
				return jsonResponse(`{"symbols":[{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]}]}`), nil
			})},
		})
		if _, err := exchange.ListInstruments(context.Background()); err != nil {
			t.Fatalf("ListInstruments() error = %v", err)
		}
		if calls != 3 {
			t.Fatalf("calls = %d, want 3", calls)
		}
		if exchange.RetryCount() != 2 {
			t.Fatalf("retry count = %d, want 2", exchange.RetryCount())
		}
	})

	t.Run("permanent client failure", func(t *testing.T) {
		calls := 0
		exchange := binance.New(discardLogger, binance.Options{
			BaseURL: "https://fixture.invalid", RetryAttempts: 5, RetryBaseDelay: time.Millisecond,
			Limiter: rate.NewLimiter(rate.Inf, 1), HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return statusResponse(http.StatusBadRequest, `{"code":-1100,"msg":"bad request"}`), nil
			})},
		})
		if _, err := exchange.ListInstruments(context.Background()); err == nil {
			t.Fatal("ListInstruments() accepted permanent client failure")
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want no retry", calls)
		}
	})
}

func TestExchangeRetriesHungAttemptAfterRequestTimeout(t *testing.T) {
	calls := 0
	exchange := binance.New(discardLogger, binance.Options{
		BaseURL: "https://fixture.invalid", RetryAttempts: 2, RetryBaseDelay: time.Millisecond, RequestTimeout: 20 * time.Millisecond,
		Limiter: rate.NewLimiter(rate.Inf, 1), HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				<-request.Context().Done()
				return nil, request.Context().Err()
			}
			return jsonResponse(`{"symbols":[{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]}]}`), nil
		})},
	})
	if _, err := exchange.ListInstruments(context.Background()); err != nil {
		t.Fatalf("ListInstruments() error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want the hung attempt retried once", calls)
	}
}

// Rate limits are logged with their status and the end of the pause they
// start, a ban of the IP address as an urgent error, and so is their end.
func TestExchangeLogsRateLimitPauses(t *testing.T) {
	for _, test := range []struct {
		status int
		want   []string
	}{
		{http.StatusTooManyRequests, []string{"level=WARN", "status=429 paused_until=2000-01-01T00:01:00", "level=INFO"}},
		{http.StatusTeapot, []string{"level=ERROR", "status=418 paused_until=2000-01-01T00:01:00", "urgent=true", "level=INFO"}},
	} {
		t.Run(strconv.Itoa(test.status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				calls := 0
				exchange := binance.New(slog.New(slog.NewTextHandler(&logs, nil)), binance.Options{
					BaseURL: "https://fixture.invalid", RetryAttempts: 1, Limiter: rate.NewLimiter(rate.Inf, 1),
					HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
						if calls++; calls > 1 {
							return jsonResponse(`[]`), nil
						}
						response := statusResponse(test.status, `{"code":-1003,"msg":"too many requests"}`)
						response.Header.Set("Retry-After", "60")
						return response, nil
					})},
				})
				request := market.CandleRequest{Symbol: "BTCUSDT", Interval: market.IntervalDay, Limit: 10, ClosedBefore: time.Now()}
				if _, err := exchange.ListClosedCandles(t.Context(), request); err == nil {
					t.Fatal("a rate-limited request succeeded")
				}
				for range 2 {
					if _, err := exchange.ListClosedCandles(t.Context(), request); err != nil {
						t.Fatal(err)
					}
				}
				output := logs.String()
				if strings.Count(output, "\n") != 2 {
					t.Fatalf("logged %q, want the pause and its end", output)
				}
				for _, want := range test.want {
					if !strings.Contains(output, want) {
						t.Fatalf("logged %q, want %q", output, want)
					}
				}
			})
		})
	}
}

// A later response that asks for a shorter pause does not shorten the one in
// effect, and a server failure after it is not a recovery.
func TestExchangeLogsThePauseInEffect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		later := []int{http.StatusServiceUnavailable, http.StatusOK}
		exchange := binance.New(slog.New(slog.NewTextHandler(&logs, nil)), binance.Options{
			BaseURL: "https://fixture.invalid", RetryAttempts: 1, Limiter: rate.NewLimiter(rate.Inf, 1),
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				limited := func(after time.Duration, retryAfter string) (*http.Response, error) {
					time.Sleep(after)
					response := statusResponse(http.StatusTooManyRequests, `{"code":-1003,"msg":"too many requests"}`)
					response.Header.Set("Retry-After", retryAfter)
					return response, nil
				}
				switch request.URL.Query().Get("symbol") {
				case "LONGUSDT":
					return limited(time.Second, "120")
				case "SHORTUSDT":
					return limited(2*time.Second, "10")
				}
				status := later[0]
				later = later[1:]
				return statusResponse(status, `[]`), nil
			})},
		})
		get := func(symbol string) {
			_, _ = exchange.ListClosedCandles(t.Context(), market.CandleRequest{Symbol: symbol, Interval: market.IntervalDay, Limit: 10, ClosedBefore: time.Now()})
		}
		var requests sync.WaitGroup
		requests.Go(func() { get("LONGUSDT") })
		requests.Go(func() { get("SHORTUSDT") })
		requests.Wait()
		if output := logs.String(); strings.Count(output, "paused_until=2000-01-01T00:02:01") != 2 {
			t.Fatalf("logged %q, want both records to name the end of the longer pause", output)
		}
		get("BTCUSDT")
		if output := logs.String(); strings.Contains(output, "level=INFO") {
			t.Fatalf("logged %q, want no recovery after a server failure", output)
		}
		get("BTCUSDT")
		if output := logs.String(); strings.Count(output, "level=INFO") != 1 {
			t.Fatalf("logged %q, want the recovery", output)
		}
	})
}

func TestExchangeUsesDiscoveryRequestWeightMetadata(t *testing.T) {
	limiter := rate.NewLimiter(rate.Inf, 4)
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(`{"rateLimits":[{"rateLimitType":"REQUEST_WEIGHT","interval":"MINUTE","limit":1200}],"symbols":[{"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","permissions":["SPOT"]}]}`), nil
	})}
	exchange := binance.New(discardLogger, binance.Options{BaseURL: "https://fixture.invalid", HTTPClient: httpClient, Limiter: limiter})

	if _, err := exchange.ListInstruments(context.Background()); err != nil {
		t.Fatalf("ListInstruments() error = %v", err)
	}
	if got := limiter.Limit(); got != rate.Limit(18) {
		t.Fatalf("shared limiter rate = %v, want 18 weight/second with headroom", got)
	}
}

func TestExchangeRetryBackoffHonorsCancellation(t *testing.T) {
	called := make(chan struct{}, 1)
	exchange := binance.New(discardLogger, binance.Options{
		BaseURL: "https://fixture.invalid", RetryAttempts: 5, RetryBaseDelay: time.Hour,
		Limiter: rate.NewLimiter(rate.Inf, 1), HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			called <- struct{}{}
			return nil, errors.New("temporary transport failure")
		})},
	})
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := exchange.ListInstruments(ctx)
		result <- err
	}()
	<-called
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ListInstruments() error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("retry backoff ignored cancellation")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func jsonResponse(body string) *http.Response {
	return statusResponse(http.StatusOK, body)
}

func statusResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}
