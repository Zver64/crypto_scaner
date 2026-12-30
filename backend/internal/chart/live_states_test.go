package chart

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/indicator/candle"
	"crypto-scanner/internal/market"
	marketlive "crypto-scanner/internal/market/live"
)

// closesStore holds the closed candles storage returns, the newest last.
type closesStore struct{ candles []market.Candle }

func (store *closesStore) GetActiveInstrumentBySymbol(context.Context, string) (market.Instrument, error) {
	return market.Instrument{ID: 1, Symbol: "BTCUSDT"}, nil
}

func (store *closesStore) ListCandlePage(_ context.Context, _ int64, _ market.CandleInterval, _ *time.Time, limit int) (market.CandlePage, error) {
	split := max(0, len(store.candles)-limit)
	return market.CandlePage{Candles: append([]market.Candle(nil), store.candles[split:]...), HasMore: split > 0}, nil
}

type noShapes struct{}

func (noShapes) Outputs() []string        { return nil }
func (noShapes) Lookback(Canvas, int) int { return 0 }
func (noShapes) Draw(Canvas) []Shape      { return nil }

type noCatalog struct{}

func (noCatalog) ChartCatalog(market.CandleInterval) []CatalogIndicator { return nil }

// A session open for long keeps the streamed candles only until storage has
// them, so prices do not cost more with every close.
func TestLiveSessionForgetsStoredStreamStates(t *testing.T) {
	const stored, closes, lag = 300, 100, 3
	registry, err := indicator.NewRegistry(candle.New())
	if err != nil {
		t.Fatal(err)
	}
	drawers, err := NewDrawers(registry, Palette{Colors: []string{"yellow.5"}, Bullish: "green.6", Bearish: "red.6"}, noShapes{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	all := make([]market.Candle, stored+closes)
	for i := range all {
		all[i] = market.Candle{OpenTime: time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC), Open: 1, High: 2, Low: 1, Close: 1 + float64(i%2)}
	}
	store := &closesStore{candles: all[:stored]}
	service, err := NewService(store, registry, drawers, noCatalog{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	session := service.NewLiveSession("BTCUSDT", market.IntervalHour)
	for i := stored; i < len(all); i++ {
		// Storage lags the stream by some closes.
		store.candles = all[:max(stored, i-lag+1)]
		for _, final := range []bool{false, true} {
			trigger, _ := session.Apply(marketlive.Message{Kind: marketlive.KindUpdate, Candle: &marketlive.CandleState{Candle: all[i], Final: final}})
			frame, ok, err := session.Next(t.Context(), trigger, DefaultRange, nil)
			if err != nil || !ok {
				t.Fatalf("Next() ok=%v error=%v", ok, err)
			}
			if last := frame.Page.Candles[len(frame.Page.Candles)-1]; !last.OpenTime.Equal(all[i].OpenTime) {
				t.Fatalf("the chart ends at %v, want %v", last.OpenTime, all[i].OpenTime)
			}
		}
	}
	if len(session.states) > lag+1 {
		t.Fatalf("the session keeps %d stream states after %d closes, want at most the %d storage lacks", len(session.states), closes, lag)
	}
}
