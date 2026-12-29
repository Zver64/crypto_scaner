package marketsync_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/marketsync"
)

func TestSyncEnsuresHistoryDepthForEverySupportedInterval(t *testing.T) {
	for _, interval := range market.CandleIntervals() {
		interval := interval
		for _, scenario := range []string{"empty", "short", "sufficient", "longer", "internal gap", "stale", "young listing", "no closed history", "paginated forward"} {
			t.Run(string(interval)+"/"+scenario, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
					all := intervalCandles(interval, 1202)
					var stored []market.Candle
					want := 1000
					switch scenario {
					case "empty":
					case "short":
						stored = cloneCandles(all[len(all)-51 : len(all)-1])
					case "sufficient":
						stored = cloneCandles(all[len(all)-1001 : len(all)-1])
					case "longer":
						stored = cloneCandles(all[len(all)-1101 : len(all)-1])
						want = 1100
					case "internal gap":
						stored = cloneCandles(all[len(all)-1001 : len(all)-1])
						stored = append(stored[:400], stored[401:]...)
					case "stale":
						stored = cloneCandles(all[len(all)-61 : len(all)-11])
					case "young listing":
						all = intervalCandles(interval, 74)
						stored = cloneCandles(all[23:73])
						want = 73
					case "no closed history":
						all = intervalCandles(interval, 1)
						want = 0
					case "paginated forward":
						all = intervalCandles(interval, 2202)
						stored = cloneCandles(all[:1])
						want = 2201
					}

					exchange := &historyExchange{instrument: instrument, candles: all}
					store := &historyStore{fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}}, candles: stored}
					synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(interval))
					if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
						t.Fatal(err)
					}
					assertContinuousHistory(t, store, interval, want)
					requestsAfterRepair := len(exchange.requests)

					restarted := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(interval))
					if err := syncAndBackfill(t.Context(), restarted); err != nil {
						t.Fatal(err)
					}
					assertContinuousHistory(t, store, interval, want)
					if len(exchange.requests)-requestsAfterRepair != 1 {
						t.Fatalf("completed repair made %d requests, want one latest-close recheck", len(exchange.requests)-requestsAfterRepair)
					}
					if scenario == "short" {
						last := exchange.requests[requestsAfterRepair-1]
						if !last.HistoryRepair || last.AfterOpenTime != nil || !last.ClosedBefore.Equal(stored[0].OpenTime) || last.Limit != 950 {
							t.Fatalf("prefix request = %#v, want 950 candles exclusively before oldest row", last)
						}
					}
				})
			})
		}
	}
}

func TestForwardPaginationResumesFromPersistedProgressAfterFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
		all := intervalCandles(market.IntervalHour, 2202)
		store := &historyStore{
			fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}},
			candles:         cloneCandles(all[:1]),
		}
		exchangeErr := errors.New("interrupted after first page")
		exchange := &historyExchange{instrument: instrument, candles: all, failAtRequest: 2, requestErr: exchangeErr}
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(market.IntervalHour))

		if err := syncAndBackfill(t.Context(), synchronizer); !errors.Is(err, exchangeErr) {
			t.Fatalf("Sync() error = %v, want pagination failure", err)
		}
		if len(store.candles) != 1000 {
			t.Fatalf("persisted progress = %d candles, want first page retained including overlap", len(store.candles))
		}
		exchange.failAtRequest = 0
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		assertContinuousHistory(t, store, market.IntervalHour, 2201)
	})
}

func TestHistoryRepairDatabaseFailureDoesNotAdvanceCoverage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
		all := intervalCandles(market.IntervalDay, 1202)
		storeErr := errors.New("temporary database failure")
		store := &historyStore{
			fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}},
			candles:         cloneCandles(all[len(all)-51 : len(all)-1]),
			upsertErrOnce:   storeErr,
		}
		exchange := &historyExchange{instrument: instrument, candles: all}
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(market.IntervalDay))

		if err := syncAndBackfill(t.Context(), synchronizer); !errors.Is(err, storeErr) {
			t.Fatalf("Sync() error = %v, want storage failure", err)
		}
		if len(store.candles) != 50 || len(store.coverage) != 0 {
			t.Fatalf("failed write advanced history=%d or coverage=%#v", len(store.candles), store.coverage)
		}
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		assertContinuousHistory(t, store, market.IntervalDay, 1000)
	})
}

func TestHistoryRepairFailureKeepsDurableProgressAndDoesNotMarkExhausted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
		all := intervalCandles(market.IntervalDay, 1202)
		stored := cloneCandles(all[len(all)-51 : len(all)-1])
		exchangeErr := errors.New("temporary Binance failure")
		exchange := &historyExchange{instrument: instrument, candles: all, repairErr: exchangeErr}
		store := &historyStore{fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}}, candles: stored}
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(market.IntervalDay))

		if err := syncAndBackfill(t.Context(), synchronizer); !errors.Is(err, exchangeErr) {
			t.Fatalf("Sync() error = %v, want repair failure", err)
		}
		if len(store.coverage) != 0 {
			t.Fatalf("API failure persisted false exhaustion marker: %#v", store.coverage)
		}
		exchange.repairErr = nil
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		assertContinuousHistory(t, store, market.IntervalDay, 1000)
	})
}

func TestEmptyGapIsNotRequestedAgainBeforeItsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
		all := intervalCandles(market.IntervalDay, 1003)
		halted := all[500].OpenTime
		listed := append(cloneCandles(all[:500]), all[501:]...) // the exchange has no candle for the halt
		exchange := &historyExchange{instrument: instrument, candles: listed}
		store := &historyStore{fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}}, candles: cloneCandles(listed[:len(listed)-1])}
		gapRequests := func(from int) int {
			count := 0
			for _, request := range exchange.requests[from:] {
				if request.AfterOpenTime != nil && request.AfterOpenTime.Equal(halted.Add(-time.Millisecond)) {
					count++
				}
			}
			return count
		}
		var logs bytes.Buffer
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.NewJSONHandler(&logs, nil)), 1, 1000, market.BinanceSpotSyncProfile(market.IntervalDay))

		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		if gapRequests(0) != 1 || !strings.Contains(logs.String(), `"gap_ranges_repaired":0`) {
			t.Fatalf("first run made %d gap requests and logged %s, want one request not counted as repaired", gapRequests(0), logs.String())
		}
		requests := len(exchange.requests)
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		if gapRequests(requests) != 0 {
			t.Fatal("a verified-empty gap was requested again before its retry")
		}

		time.Sleep(8 * 24 * time.Hour)
		requests = len(exchange.requests)
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		if gapRequests(requests) != 1 {
			t.Fatalf("expired empty gap made %d requests, want a retry", gapRequests(requests))
		}
	})
}

func TestInstrumentWithoutClosedCandlesIsRequestedAgainNextRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
		exchange := &historyExchange{instrument: instrument, candles: intervalCandles(market.IntervalHour, 1)}
		store := &historyStore{fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}}}
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(market.IntervalHour))
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		if len(store.coverage) != 0 {
			t.Fatalf("an instrument without candles was recorded as exhausted: %#v", store.coverage)
		}

		time.Sleep(time.Hour)
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		assertContinuousHistory(t, store, market.IntervalHour, 1)
	})
}

func TestUnchangedHistoryIsSummarizedOncePerRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		instrument := market.Instrument{ID: 1, Symbol: "BTCUSDT", Active: true}
		all := intervalCandles(market.IntervalDay, 74)
		exchange := &historyExchange{instrument: instrument, candles: all}
		store := &historyStore{fakeMarketStore: fakeMarketStore{active: []market.Instrument{instrument}}, candles: cloneCandles(all[23:73])}
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, 1000, market.BinanceSpotSyncProfile(market.IntervalDay))
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		store.summaries = 0

		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		if store.summaries != 1 {
			t.Fatalf("young listing with current coverage was summarized %d times, want once", store.summaries)
		}
		assertContinuousHistory(t, store, market.IntervalDay, 73)
	})
}

// syncAndBackfill synchronizes and then loads the older history left to load.
func syncAndBackfill(ctx context.Context, synchronizer *marketsync.Synchronizer) error {
	err := synchronizer.Sync(ctx)
	for more := err == nil; more && err == nil; {
		more, err = synchronizer.Backfill(ctx)
	}
	return err
}

// An instrument whose older history fails to load does not stop the others,
// and the next run of the same candle resumes only it.
func TestBackfillContinuesPastAFailedInstrument(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const depth = 2500
		active := []market.Instrument{{ID: 1, Symbol: "BTCUSDT", Active: true}, {ID: 2, Symbol: "ETHUSDT", Active: true}}
		exchange := &endlessExchange{active: active, failing: "BTCUSDT"}
		store := &fakeMarketStore{active: active}
		synchronizer := marketsync.New(exchange, marketsync.NewObservableStore(store), slog.New(slog.DiscardHandler), 1, depth, market.BinanceSpotSyncProfile(market.IntervalHour))
		assertCounts := func(btc, eth int, repairs int64) {
			t.Helper()
			histories, err := store.SummarizeCandleHistory(t.Context(), []int64{1, 2}, market.IntervalHour, 2*depth)
			if err != nil {
				t.Fatal(err)
			}
			if histories[1].Count != btc || histories[2].Count != eth || exchange.repairs.Load() != repairs {
				t.Fatalf("stored %d and %d candles after %d repairs, want %d and %d after %d", histories[1].Count, histories[2].Count, exchange.repairs.Load(), btc, eth, repairs)
			}
		}

		if err := syncAndBackfill(t.Context(), synchronizer); !errors.Is(err, marketsync.ErrInstrumentsFailed) || !errors.Is(err, errRepair) {
			t.Fatalf("error = %v, want the failed instrument", err)
		}
		assertCounts(1000, depth, 3)
		exchange.failing = ""
		if err := syncAndBackfill(t.Context(), synchronizer); err != nil {
			t.Fatal(err)
		}
		assertCounts(depth, depth, 5)
	})
}

func assertContinuousHistory(t *testing.T, store *historyStore, interval market.CandleInterval, want int) {
	t.Helper()
	latest, err := store.ListLatestCandles(t.Context(), []int64{1}, interval, 3000)
	if err != nil {
		t.Fatal(err)
	}
	got := latest[1]
	if len(got) != want {
		t.Fatalf("got %d candles, want %d", len(got), want)
	}
	seen := make(map[time.Time]struct{}, len(got))
	for index, candle := range got {
		if _, duplicate := seen[candle.OpenTime]; duplicate {
			t.Fatalf("duplicate candle at %s", candle.OpenTime)
		}
		seen[candle.OpenTime] = struct{}{}
		if index > 0 && !interval.NextOpenTime(got[index-1].OpenTime).Equal(candle.OpenTime) {
			t.Fatalf("history gap between %s and %s", got[index-1].OpenTime, candle.OpenTime)
		}
	}
}

// A deterministic exchange fixture honors both exclusive boundaries and the
// Binance page limit. Its source also includes the currently open candle.
type historyExchange struct {
	instrument    market.Instrument
	candles       []market.Candle
	requests      []market.CandleRequest
	repairErr     error
	failAtRequest int
	requestErr    error
}

func (e *historyExchange) ListInstruments(context.Context) ([]market.Instrument, error) {
	return []market.Instrument{e.instrument}, nil
}

func (*historyExchange) RetryCount() uint64 { return 0 }

func (e *historyExchange) ListClosedCandles(_ context.Context, request market.CandleRequest) ([]market.Candle, error) {
	e.requests = append(e.requests, request)
	if e.failAtRequest > 0 && len(e.requests) == e.failAtRequest {
		return nil, e.requestErr
	}
	if request.HistoryRepair && e.repairErr != nil {
		return nil, e.repairErr
	}
	var result []market.Candle
	for _, candle := range e.candles {
		if candle.CloseTime.Before(request.ClosedBefore) && (request.AfterOpenTime == nil || candle.OpenTime.After(*request.AfterOpenTime)) {
			result = append(result, candle)
		}
	}
	if len(result) > request.Limit {
		if request.AfterOpenTime == nil {
			result = result[len(result)-request.Limit:]
		} else {
			result = result[:request.Limit]
		}
	}
	return result, nil
}

type historyStore struct {
	fakeMarketStore
	candles       []market.Candle
	coverage      map[string]market.HistoryCoverage
	upsertErrOnce error
	summaries     int
}

func (s *historyStore) SummarizeCandleHistory(ctx context.Context, instrumentIDs []int64, interval market.CandleInterval, limit int) (map[int64]marketsync.HistorySummary, error) {
	s.summaries++
	latest, err := s.ListLatestCandles(ctx, instrumentIDs, interval, limit)
	return s.summarizeLatest(latest, interval), err
}

func (s *historyStore) ListLatestCandles(_ context.Context, instrumentIDs []int64, _ market.CandleInterval, limit int) (map[int64][]market.Candle, error) {
	result := cloneCandles(s.candles)
	sort.Slice(result, func(i, j int) bool { return result[i].OpenTime.Before(result[j].OpenTime) })
	return map[int64][]market.Candle{instrumentIDs[0]: result[max(len(result)-limit, 0):]}, nil
}

func (s *historyStore) UpsertCandlesWithChanges(_ context.Context, candles []market.Candle) ([]market.Candle, error) {
	previous := cloneCandles(s.candles)
	if err := s.upsert(candles); err != nil {
		return nil, err
	}
	changed := make([]market.Candle, 0, len(candles))
	for _, candle := range candles {
		found := false
		for _, old := range previous {
			if old.Interval == candle.Interval && old.OpenTime.Equal(candle.OpenTime) {
				found = true
				if !reflect.DeepEqual(old, candle) {
					changed = append(changed, candle)
				}
				break
			}
		}
		if !found {
			changed = append(changed, candle)
		}
	}
	return changed, nil
}

func (s *historyStore) upsert(candles []market.Candle) error {
	if len(candles) > 0 && s.upsertErrOnce != nil {
		err := s.upsertErrOnce
		s.upsertErrOnce = nil
		return err
	}
	for _, candle := range candles {
		found := false
		for i := range s.candles {
			if s.candles[i].Interval == candle.Interval && s.candles[i].OpenTime.Equal(candle.OpenTime) {
				s.candles[i] = candle
				found = true
				break
			}
		}
		if !found {
			s.candles = append(s.candles, candle)
		}
	}
	return nil
}

func (s *historyStore) ListCandleHistoryCoverage(_ context.Context, instrumentIDs []int64, interval market.CandleInterval) (map[int64]market.HistoryCoverage, error) {
	coverages := map[int64]market.HistoryCoverage{}
	for _, id := range instrumentIDs {
		if coverage, found := s.coverage[coverageKey(id, interval)]; found {
			coverages[id] = coverage
		}
	}
	return coverages, nil
}

func (s *historyStore) SaveCandleHistoryCoverage(_ context.Context, coverage market.HistoryCoverage) error {
	if s.coverage == nil {
		s.coverage = map[string]market.HistoryCoverage{}
	}
	s.coverage[coverageKey(coverage.InstrumentID, coverage.Interval)] = coverage
	return nil
}

func coverageKey(instrumentID int64, interval market.CandleInterval) string {
	return fmt.Sprintf("%d:%s", instrumentID, interval)
}

func cloneCandles(candles []market.Candle) []market.Candle {
	return append([]market.Candle(nil), candles...)
}

func intervalCandles(interval market.CandleInterval, count int) []market.Candle {
	open := interval.OpenTime(time.Now().UTC())
	for range count - 1 {
		open = previousOpenTime(interval, open)
	}
	candles := make([]market.Candle, count)
	for index := range candles {
		closeTime := interval.NextOpenTime(open).Add(-time.Millisecond)
		candles[index] = market.Candle{
			InstrumentID: 1, Interval: interval, OpenTime: open, CloseTime: closeTime,
			Open: 1, High: 2, Low: 0.5, Close: 1.5, Volume: 1,
		}
		open = interval.NextOpenTime(open)
	}
	return candles
}

func previousOpenTime(interval market.CandleInterval, open time.Time) time.Time {
	switch interval {
	case market.IntervalHour:
		return open.Add(-time.Hour)
	case market.IntervalDay:
		return open.AddDate(0, 0, -1)
	case market.IntervalWeek:
		return open.AddDate(0, 0, -7)
	case market.IntervalMonth:
		return open.AddDate(0, -1, 0)
	default:
		panic("unsupported candle interval")
	}
}
