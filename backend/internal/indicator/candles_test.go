package indicator_test

import (
	"testing"
	"time"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/indicator/talib"
	"crypto-scanner/internal/market"
)

func TestCalculateCandlesKeepsClosedHistoryIndependentOfLiveContext(t *testing.T) {
	registry, err := indicator.NewRegistry(talib.New()...)
	if err != nil {
		t.Fatal(err)
	}
	selection := indicator.Selection{Type: talib.RSIType, Parameters: indicator.Parameters{"period": 14}}
	candles := make([]market.Candle, 200)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range candles {
		candles[i] = market.Candle{OpenTime: start.AddDate(0, 0, i), Close: float64(i + 1)}
	}
	closed, err := registry.CalculateCandles(indicator.NewHistory(market.IntervalDay, candles), 0, 0, selection)
	if err != nil {
		t.Fatal(err)
	}
	live := append(append([]market.Candle(nil), candles...), market.Candle{OpenTime: start.AddDate(0, 0, 200), Close: 500})
	extended, err := registry.CalculateCandles(indicator.NewHistory(market.IntervalDay, live), 0, 0, selection)
	if err != nil {
		t.Fatal(err)
	}
	points := closed.Series[0].Points
	if len(points) != 186 {
		t.Fatalf("closed points = %d, want 186", len(points))
	}
	if len(extended.Series[0].Points) != len(points)+1 {
		t.Fatal("live point missing")
	}
	for i, point := range points {
		if point != extended.Series[0].Points[i] {
			t.Fatalf("closed point %d changed with live price", i)
		}
	}
	if len(candles) != 200 || candles[199].Close != 200 {
		t.Fatal("live context mutated closed history")
	}
}

func TestCalculateCandlesDoesNotWarmAcrossGaps(t *testing.T) {
	registry, _ := indicator.NewRegistry(talib.New()...)
	candles := make([]market.Candle, 16)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range candles {
		offset := i
		if i >= 8 {
			offset++
		}
		candles[i] = market.Candle{OpenTime: start.AddDate(0, 0, offset), Close: float64(i + 1)}
	}
	result, err := registry.CalculateCandles(indicator.NewHistory(market.IntervalDay, candles), 0, 0, indicator.Selection{Type: talib.RSIType, Parameters: indicator.Parameters{"period": 14}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Series[0].Points) != 0 {
		t.Fatal("RSI warmed across missing day")
	}
}
