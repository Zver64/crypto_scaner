package chart_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/indicator/candle"
	indicatortalib "crypto-scanner/internal/indicator/talib"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"
)

// historyStub serves the newest candles of its history like storage does.
type historyStub struct {
	candles      []market.Candle
	resolveCalls int
	limits       []int
}

func (store *historyStub) GetActiveInstrumentBySymbol(_ context.Context, symbol string) (market.Instrument, error) {
	store.resolveCalls++
	return market.Instrument{ID: 1, Symbol: symbol, Active: true}, nil
}

func (store *historyStub) ListCandlePage(_ context.Context, _ int64, _ market.CandleInterval, _ *time.Time, limit int) (market.CandlePage, error) {
	store.limits = append(store.limits, limit)
	split := max(0, len(store.candles)-limit)
	return market.CandlePage{Candles: slices.Clone(store.candles[split:]), HasMore: split > 0}, nil
}

func TestLiveSessionReloadsOnlyTheTailOfContiguousHistory(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := &historyStub{candles: testCandles(start, 600)}
	service := newLiveTestService(t, store)
	session := service.NewLiveSession("BTCUSDT", market.IntervalHour)
	key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
	selections := []indicator.Selection{{Type: indicatortalib.RSIType, Parameters: indicator.Parameters{"period": 14}}}
	window := rsiWindow(t)

	trigger, _ := session.Apply(marketlive.Message{Kind: marketlive.KindSnapshot, Key: key})
	if _, ok, err := session.Next(context.Background(), trigger, chart.DefaultRange, selections); err != nil || !ok {
		t.Fatalf("first Next() ok=%v error=%v", ok, err)
	}
	// A correction and a new close reach storage, then the stream reports it.
	store.candles[len(store.candles)-1].Close += 5
	store.candles = append(store.candles, testCandles(start.Add(600*time.Hour), 1)...)
	closed := store.candles[len(store.candles)-1]
	trigger, _ = session.Apply(marketlive.Message{Kind: marketlive.KindUpdate, Key: key, Candle: &marketlive.CandleState{Candle: closed, Final: true}})
	frame, ok, err := session.Next(context.Background(), trigger, chart.DefaultRange, selections)
	if err != nil || !ok || !frame.Snapshot {
		t.Fatalf("stream Next() ok=%v snapshot=%v error=%v", ok, frame.Snapshot, err)
	}
	if store.resolveCalls != 1 || !slices.Equal(store.limits, []int{chart.DefaultRange + window - 1, 16}) {
		t.Fatalf("store resolve calls=%d limits=%v, want one lookup, a full load, and a tail reload", store.resolveCalls, store.limits)
	}

	want, err := service.Build(context.Background(), chart.Request{Symbol: "BTCUSDT", Interval: market.IntervalHour, Limit: chart.DefaultRange, Indicators: selections})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(frame.Page.Candles, want.Candles) || !frame.Page.HasMore {
		t.Fatalf("tail reload candles differ from a full build")
	}
	got, expected := rsiPoints(t, frame.Page), rsiPoints(t, want)
	if !slices.Equal(got, expected) {
		t.Fatalf("tail reload RSI differs from a full build: %d points vs %d", len(got), len(expected))
	}
}

func TestLiveSessionReloadsEverythingWhenTheTailIsNotEnough(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	gapped := testCandles(start, 300)
	tests := []struct {
		name    string
		history []market.Candle
		trigger func(*chart.LiveSession, []market.Candle) chart.Trigger
		limit   int
	}{
		// Sync commits and recovery may correct any stored candle.
		{name: "stream snapshot", history: testCandles(start, 300), trigger: applySnapshot, limit: 200},
		// A repaired gap is invisible in the newest candles.
		{name: "gap in range", history: append(gapped[:250:250], gapped[251:]...), trigger: applyClose, limit: 200},
		// Older candles may have been backfilled since the first load.
		{name: "short range", history: testCandles(start, 30), trigger: applyClose, limit: 200},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &historyStub{candles: test.history}
			session := newLiveTestService(t, store).NewLiveSession("BTCUSDT", market.IntervalHour)
			if _, _, err := session.Next(context.Background(), applySnapshot(session, nil), chart.DefaultRange, nil); err != nil {
				t.Fatal(err)
			}
			if _, _, err := session.Next(context.Background(), test.trigger(session, store.candles), chart.DefaultRange, nil); err != nil {
				t.Fatal(err)
			}
			if store.resolveCalls != 1 || !slices.Equal(store.limits, []int{test.limit, test.limit}) {
				t.Fatalf("store resolve calls=%d limits=%v, want two full loads after one lookup", store.resolveCalls, store.limits)
			}
		})
	}
}

// A chart whose calculation fails warns once however many trades repeat it,
// and logs its recovery.
func TestLiveSessionWarnsAboutFailedCalculations(t *testing.T) {
	module := &failingModule{Implementation: candle.New()}
	registry, err := indicator.NewRegistry(module)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	store := &historyStub{candles: testCandles(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 600)}
	service, err := chart.NewService(store, registry, testDrawers(t, registry), emptyCatalog{}, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	session := service.NewLiveSession("BTCUSDT", market.IntervalHour)
	next := func() bool {
		_, ok, err := session.Next(t.Context(), applySnapshot(session, nil), chart.DefaultRange, []indicator.Selection{{Type: candle.Type}})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	module.err = errors.New("calculation failed")
	if next() || next() {
		t.Fatal("a failed calculation sent a frame")
	}
	module.err = nil
	if !next() || !next() {
		t.Fatal("no frame after the calculation recovered")
	}
	if output := logs.String(); strings.Count(output, "\n") != 2 || strings.Count(output, "level=WARN") != 1 || strings.Count(output, "level=INFO") != 1 {
		t.Fatalf("logged %q, want one warning and one recovery", output)
	}
}

// failingModule fails calculations with err unless it is nil.
type failingModule struct {
	indicator.Implementation
	err error
}

func (module *failingModule) Calculate(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, error) {
	if module.err != nil {
		return indicator.Result{}, module.err
	}
	return module.Implementation.Calculate(parameters, inputs)
}

func applySnapshot(session *chart.LiveSession, _ []market.Candle) chart.Trigger {
	trigger, _ := session.Apply(marketlive.Message{Kind: marketlive.KindSnapshot, Key: kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}})
	return trigger
}

func applyClose(session *chart.LiveSession, history []market.Candle) chart.Trigger {
	closed := history[len(history)-1]
	trigger, _ := session.Apply(marketlive.Message{Kind: marketlive.KindUpdate, Key: kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}, Candle: &marketlive.CandleState{Candle: closed, Final: true}})
	return trigger
}

func newLiveTestService(t *testing.T, store chart.Store) *chart.Service {
	t.Helper()
	return newTestService(t, store, emptyCatalog{})
}

// rsiWindow is the chart window of RSI 14, the warm-up the tests load.
func rsiWindow(t *testing.T) int {
	t.Helper()
	registry, err := indicator.NewRegistry(indicatortalib.New()...)
	if err != nil {
		t.Fatal(err)
	}
	window, err := registry.Window(indicator.Selection{Type: indicatortalib.RSIType, Parameters: indicator.Parameters{"period": 14}})
	if err != nil {
		t.Fatal(err)
	}
	return window
}
