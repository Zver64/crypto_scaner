package chart_test

import (
	"encoding/json"
	"log/slog"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"
)

// liveChart is a live session beside the storage it reads.
type liveChart struct {
	t          *testing.T
	registry   *indicator.Registry
	drawers    *chart.Drawers
	store      *historyStub
	session    *chart.LiveSession
	limit      int
	selections []indicator.Selection
	// oldest opened the range, which starts there however many candles close.
	oldest time.Time
}

// request asks for the newest limit candles with selections.
func (live *liveChart) request(limit int, selections []indicator.Selection) {
	live.limit, live.selections = limit, selections
	live.oldest = live.store.candles[len(live.store.candles)-limit].OpenTime
}

// build is the chart of the newest limit candles of candles built from
// scratch.
func (live *liveChart) build(candles []market.Candle, limit int) chart.Page {
	live.t.Helper()
	service, err := chart.NewService(&historyStub{candles: candles}, live.registry, live.drawers, emptyCatalog{}, slog.New(slog.DiscardHandler))
	if err != nil {
		live.t.Fatal(err)
	}
	page, err := service.Build(live.t.Context(), chart.Request{Symbol: "BTCUSDT", Interval: market.IntervalHour, Limit: limit, Indicators: live.selections})
	if err != nil {
		live.t.Fatal(err)
	}
	return page
}

// receive applies message and requires the frame of trigger to be the chart
// of closed, followed by forming unless it is nil, built from scratch: whole
// or, after a price, its last candle.
func (live *liveChart) receive(step string, message marketlive.Message, closed []market.Candle, forming *market.Candle) {
	live.t.Helper()
	message.Key = kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
	trigger, _ := live.session.Apply(message)
	live.next(step, trigger, closed, forming)
}

func (live *liveChart) next(step string, trigger chart.Trigger, closed []market.Candle, forming *market.Candle) {
	live.t.Helper()
	frame, ok, err := live.session.Next(live.t.Context(), trigger, live.limit, live.selections)
	if err != nil || !ok {
		live.t.Fatalf("%s: Next() ok=%v error=%v", step, ok, err)
	}
	limit := 0
	for _, candle := range closed {
		if !candle.OpenTime.Before(live.oldest) {
			limit++
		}
	}
	if forming != nil {
		// The forming candle comes on top of the closed range.
		closed, limit = append(slices.Clone(closed), *forming), limit+1
	}
	want := live.build(closed, limit)
	if trigger == chart.TriggerTrade {
		want = lastCandle(want)
	}
	if frame.Snapshot != (trigger != chart.TriggerTrade) {
		live.t.Fatalf("%s: snapshot = %v", step, frame.Snapshot)
	}
	got, expected := encodePage(live.t, frame.Page), encodePage(live.t, want)
	if got != expected {
		live.t.Fatalf("%s: frame = %.2000s\nwant %.2000s", step, got, expected)
	}
}

func encodePage(t *testing.T, page chart.Page) string {
	t.Helper()
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// lastCandle is the last candle of page and what it calculated.
func lastCandle(page chart.Page) chart.Page {
	page.Candles = page.Candles[len(page.Candles)-1:]
	last := page.Candles[0].OpenTime
	for _, shape := range page.Shapes {
		switch {
		case shape.Line != nil:
			shape.Line.Points = slices.DeleteFunc(shape.Line.Points, func(point chart.LinePoint) bool { return point.Time.Before(last) })
		case shape.Area != nil:
			shape.Area.Points = slices.DeleteFunc(shape.Area.Points, func(point chart.AreaPoint) bool { return point.Time.Before(last) })
		case shape.Markers != nil:
			shape.Markers.Points = slices.DeleteFunc(shape.Markers.Points, func(marker chart.Marker) bool { return marker.Calculated.Before(last) })
		case shape.Segments != nil:
			shape.Segments.Items = slices.DeleteFunc(shape.Segments.Items, func(segment chart.Segment) bool { return segment.Calculated.Before(last) })
		}
	}
	return page
}

// walk is a random walk of hourly candles.
func walk(count int) []market.Candle {
	random := rand.New(rand.NewPCG(5, 6))
	candles, price := testCandles(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), count), 100.0
	for i := range candles {
		candle := &candles[i]
		candle.Open, candle.Close = price, price*math.Exp(random.NormFloat64()*0.01)
		candle.High = max(price, candle.Close) * (1 + 0.005*random.Float64())
		candle.Low = min(price, candle.Close) * (1 - 0.005*random.Float64())
		candle.Volume = 1000 * math.Exp(random.NormFloat64())
		price = candle.Close
	}
	return candles
}

// Every frame of a live chart shows, for every indicator, what a chart of the
// same candles built from scratch from the same oldest candle does: after
// prices, closes storage has or still lacks, corrections, gaps, reconnections,
// and changes of the range and of the indicators.
func TestLiveChartsOfEveryIndicatorEqualFullBuilds(t *testing.T) {
	const count = 1400
	registry := drawingRegistry(t)
	drawers := applicationDrawers(t, registry)
	var selections []indicator.Selection
	for _, descriptor := range registry.Descriptors() {
		selections = append(selections, indicator.Selection{Type: descriptor.Type})
	}
	rsi := indicator.Source{Selection: indicator.Selection{Type: "rsi"}, Output: "rsi"}.Value()
	selections = append(selections, indicator.Selection{Type: "rsi"}, indicator.Selection{Type: "pivot", Parameters: indicator.Parameters{"source": rsi}},
		indicator.Selection{Type: "sma", Parameters: indicator.Parameters{"source": rsi}}, indicator.Selection{Type: "divergence", Parameters: indicator.Parameters{"left": 2, "right": 1}})
	groups := slices.Collect(slices.Chunk(selections, chart.MaxIndicators))
	for index, group := range groups {
		t.Run(string(group[0].Type), func(t *testing.T) {
			t.Parallel()
			all := walk(count + 40)
			store := &historyStub{candles: slices.Clone(all[:count])}
			service, err := chart.NewService(store, registry, drawers, emptyCatalog{}, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}
			live := &liveChart{t: t, registry: registry, drawers: drawers, store: store, session: service.NewLiveSession("BTCUSDT", market.IntervalHour)}
			live.request(chart.DefaultRange, group)
			update := func(candle market.Candle, final bool) marketlive.Message {
				return marketlive.Message{Kind: marketlive.KindUpdate, Candle: &marketlive.CandleState{Candle: candle, Final: final}}
			}
			at := count
			// forming is the forming candle as the stream reported it last.
			forming := all[at]
			trades := func(step string) {
				t.Helper()
				forming = all[at]
				for _, move := range []float64{1.02, 0.97, 1} {
					forming.Close = all[at].Close * move
					forming.High, forming.Low = max(forming.High, forming.Close), min(forming.Low, forming.Close)
					live.receive(step, update(forming, false), store.candles, &forming)
				}
			}

			live.receive("open", marketlive.Message{Kind: marketlive.KindSnapshot, Candles: []marketlive.CandleState{{Candle: all[at]}}}, store.candles, &all[at])
			trades("prices")
			for range 25 {
				// Storage has every other close by the time the stream reports it.
				stored := at%2 == 0
				if stored {
					store.candles = append(store.candles, all[at])
				}
				live.receive("close", update(all[at], true), all[:at+1], nil)
				if !stored {
					store.candles = append(store.candles, all[at])
				}
				at++
				trades("prices after a close")
			}

			store.candles[len(store.candles)-30].Close *= 1.01
			live.receive("correction", marketlive.Message{Kind: marketlive.KindUpdate}, store.candles, &forming)
			trades("prices after a correction")

			missing := len(store.candles) - 60
			lost := store.candles[missing]
			store.candles = slices.Delete(store.candles, missing, missing+1)
			live.receive("gap", marketlive.Message{Kind: marketlive.KindUpdate}, store.candles, &forming)
			trades("prices after a gap")
			store.candles = slices.Insert(store.candles, missing, lost)
			live.receive("repaired gap", marketlive.Message{Kind: marketlive.KindUpdate}, store.candles, &forming)
			trades("prices after a repaired gap")

			// Three candles closed while the stream was away.
			store.candles, at = append(store.candles, all[at:at+3]...), at+3
			forming = all[at]
			live.receive("reconnection", marketlive.Message{Kind: marketlive.KindSnapshot, Candles: []marketlive.CandleState{{Candle: forming}}}, store.candles, &forming)
			trades("prices after a reconnection")

			// The exchange has no candle for the hour after that.
			store.candles, at = append(store.candles, all[at], all[at+2]), at+3
			forming = all[at]
			live.receive("reconnection after a gap", marketlive.Message{Kind: marketlive.KindSnapshot, Candles: []marketlive.CandleState{{Candle: forming}}}, store.candles, &forming)
			trades("prices after a reconnection after a gap")

			live.request(350, group)
			live.next("longer range", chart.TriggerRange, store.candles, &forming)
			trades("prices on a longer range")
			live.request(chart.DefaultRange, groups[(index+1)%len(groups)])
			live.next("other indicators", chart.TriggerRange, store.candles, &forming)
			trades("prices with other indicators")
		})
	}
}
