package chart_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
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

// The session changes its candles in place, so every frame must still equal a
// chart built from scratch, and stay as it was sent.
func TestLiveSessionFramesEqualFullBuildsAndNeverChange(t *testing.T) {
	const count = 600
	all := testCandles(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), count+3)
	store := &historyStub{candles: slices.Clone(all[:count])}
	service := newLiveTestService(t, store)
	session := service.NewLiveSession("BTCUSDT", market.IntervalHour)
	key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
	selections := []indicator.Selection{
		{Type: indicatortalib.EMAType, Parameters: indicator.Parameters{"period": 30}},
		{Type: indicatortalib.RSIType, Parameters: indicator.Parameters{"period": 14}},
		{Type: indicatortalib.SupertrendType},
	}
	var sent []chart.Page
	var sentJSON []string
	encode := func(page chart.Page) string {
		t.Helper()
		encoded, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	next := func(message marketlive.Message) chart.Frame {
		t.Helper()
		message.Key = key
		trigger, _ := session.Apply(message)
		frame, ok, err := session.Next(t.Context(), trigger, chart.DefaultRange, selections)
		if err != nil || !ok {
			t.Fatalf("Next() ok=%v error=%v", ok, err)
		}
		sent, sentJSON = append(sent, frame.Page), append(sentJSON, encode(frame.Page))
		return frame
	}
	build := func(history []market.Candle, limit int) chart.Page {
		t.Helper()
		page, err := newLiveTestService(t, &historyStub{candles: history}).Build(t.Context(), chart.Request{Symbol: "BTCUSDT", Interval: market.IntervalHour, Limit: limit, Indicators: selections})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	trade := func(forming market.Candle) {
		t.Helper()
		frame := next(marketlive.Message{Kind: marketlive.KindUpdate, Candle: &marketlive.CandleState{Candle: forming}})
		// The forming candle comes on top of the closed range.
		want := build(append(slices.Clone(store.candles), forming), chart.DefaultRange+1)
		want.Candles = want.Candles[chart.DefaultRange:]
		for _, shape := range want.Shapes {
			if shape.Line != nil {
				shape.Line.Points = shape.Line.Points[len(shape.Line.Points)-1:]
			} else {
				shape.Area.Points = shape.Area.Points[len(shape.Area.Points)-1:]
			}
		}
		if got := encode(frame.Page); frame.Snapshot || got != encode(want) {
			t.Fatalf("tail frame = %s, want %s", got, encode(want))
		}
	}

	// The first snapshot ends with the forming candle the next trade changes.
	next(marketlive.Message{Kind: marketlive.KindSnapshot, Candles: []marketlive.CandleState{{Candle: all[count]}}})
	for index := count; index < len(all); index++ {
		forming := all[index]
		for _, move := range []float64{5, -8, 3} {
			forming.Close = all[index].Close + move
			forming.High, forming.Low = max(forming.High, forming.Close), min(forming.Low, forming.Close)
			trade(forming)
		}
		// Storage has every other close by the time the stream reports it.
		stored := index%2 == 0
		if stored {
			store.candles = append(store.candles, forming)
		}
		frame := next(marketlive.Message{Kind: marketlive.KindUpdate, Candle: &marketlive.CandleState{Candle: forming, Final: true}})
		if !stored {
			store.candles = append(store.candles, forming)
		}
		if got, want := encode(frame.Page), encode(build(store.candles, chart.DefaultRange)); !frame.Snapshot || got != want {
			t.Fatalf("snapshot after close %d differs from a full build", index)
		}
	}
	for index, page := range sent {
		if encode(page) != sentJSON[index] {
			t.Fatalf("frame %d changed after it was sent", index)
		}
	}
}

// A trade writes the forming candle into the list of the frame before,
// and the indicators read the same converted candle fields.
func TestLiveSessionKeepsOneCandleListAcrossTrades(t *testing.T) {
	module := &recordingModule{Implementation: candle.New()}
	registry, err := indicator.NewRegistry(module)
	if err != nil {
		t.Fatal(err)
	}
	drawer := &recordingDrawer{}
	drawers, err := chart.NewDrawers(registry, chart.Palette{Colors: []string{"yellow.5"}, Bullish: "green.6", Bearish: "red.6"}, drawer, nil)
	if err != nil {
		t.Fatal(err)
	}
	history := testCandles(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 601)
	service, err := chart.NewService(&historyStub{candles: history[:600]}, registry, drawers, emptyCatalog{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	session := service.NewLiveSession("BTCUSDT", market.IntervalHour)
	selections := []indicator.Selection{{Type: candle.Type}, {Type: candle.Type}}
	if _, ok, err := session.Next(t.Context(), applySnapshot(session, nil), chart.DefaultRange, selections); err != nil || !ok {
		t.Fatalf("first Next() ok=%v error=%v", ok, err)
	}
	drawer.lists, module.closes = nil, nil
	forming := history[600]
	for range 5 {
		forming.Close++
		trigger, _ := session.Apply(marketlive.Message{Kind: marketlive.KindUpdate, Candle: &marketlive.CandleState{Candle: forming}})
		if _, ok, err := session.Next(t.Context(), trigger, chart.DefaultRange, selections); err != nil || !ok {
			t.Fatalf("trade Next() ok=%v error=%v", ok, err)
		}
	}
	if len(drawer.lists) != 10 || len(slices.Compact(drawer.lists)) != 1 {
		t.Fatalf("the trades drew the candle lists %v, want one list", drawer.lists)
	}
	if len(module.closes) != 10 || len(slices.Compact(module.closes)) != 5 {
		t.Fatalf("the indicators read the closes %v, want one conversion a trade", module.closes)
	}
}

// A candle that leaves the range of a chart with the whole stored history in it
// makes older history available to the client.
func TestLiveSessionReportsOlderCandlesOnceTheRangeIsFull(t *testing.T) {
	all := testCandles(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), chart.DefaultRange+1)
	store := &historyStub{candles: all[:chart.DefaultRange]}
	session := newLiveTestService(t, store).NewLiveSession("BTCUSDT", market.IntervalHour)
	frame, ok, err := session.Next(t.Context(), applySnapshot(session, nil), chart.DefaultRange, nil)
	if err != nil || !ok || frame.Page.HasMore || frame.Page.NextBefore != nil {
		t.Fatalf("first Next() ok=%v has more=%v next before=%v error=%v, want the whole history", ok, frame.Page.HasMore, frame.Page.NextBefore, err)
	}
	store.candles = all
	frame, ok, err = session.Next(t.Context(), applyClose(session, all), chart.DefaultRange, nil)
	if err != nil || !ok || len(frame.Page.Candles) != chart.DefaultRange {
		t.Fatalf("close Next() ok=%v candles=%d error=%v", ok, len(frame.Page.Candles), err)
	}
	if oldest := all[1].OpenTime; !frame.Page.HasMore || frame.Page.NextBefore == nil || !frame.Page.NextBefore.Equal(oldest) {
		t.Fatalf("after the close has more=%v next before=%v, want candles before %v", frame.Page.HasMore, frame.Page.NextBefore, oldest)
	}
}

// Candles that leave the range stay only as long as they warm up indicators,
// so a trade on a chart open for long allocates no more than on a new one.
func TestLiveSessionTradesCostTheSameAfterManyCloses(t *testing.T) {
	const count, closes, trades = 600, 2000, 20
	all := testCandles(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), count+closes+1)
	store := &historyStub{candles: all[:count]}
	session := newLiveTestService(t, store).NewLiveSession("BTCUSDT", market.IntervalHour)
	selections := []indicator.Selection{{Type: indicatortalib.RSIType, Parameters: indicator.Parameters{"period": 14}}}
	next := func(trigger chart.Trigger) {
		t.Helper()
		if _, ok, err := session.Next(t.Context(), trigger, chart.DefaultRange, selections); err != nil || !ok {
			t.Fatalf("%v Next() ok=%v error=%v", trigger, ok, err)
		}
	}
	tradeBytes := func() uint64 {
		t.Helper()
		forming := all[len(store.candles)]
		trigger, _ := session.Apply(marketlive.Message{Kind: marketlive.KindUpdate, Candle: &marketlive.CandleState{Candle: forming}})
		next(trigger) // The first trade may grow the candle list.
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range trades {
			next(trigger)
		}
		runtime.ReadMemStats(&after)
		return (after.TotalAlloc - before.TotalAlloc) / trades
	}

	next(applySnapshot(session, nil))
	opened := tradeBytes()
	for range closes {
		store.candles = all[:len(store.candles)+1]
		next(chart.TriggerClose)
	}
	if got := tradeBytes(); got > opened*11/10 {
		t.Fatalf("a trade allocates %d bytes after %d closes, %d on a new chart", got, closes, opened)
	}
}

// recordingModule records where the closes of every calculation lie.
type recordingModule struct {
	indicator.Implementation
	closes []*float64
}

func (module *recordingModule) Calculate(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, error) {
	module.closes = append(module.closes, &inputs["close"][0])
	return module.Implementation.Calculate(parameters, inputs)
}

// recordingDrawer records where the candles of every drawing lie.
type recordingDrawer struct{ lists []*market.Candle }

func (*recordingDrawer) Outputs() []string { return nil }

func (drawer *recordingDrawer) Draw(canvas chart.Canvas) []chart.Shape {
	drawer.lists = append(drawer.lists, &canvas.Candles[0])
	return nil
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
