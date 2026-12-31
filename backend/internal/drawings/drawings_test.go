package drawings

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"crypto-scanner/internal/market"
)

type storeFake struct {
	Store
	symbol string
	saved  Drawing
	saves  int
}

func (store *storeFake) SaveDrawing(_ context.Context, _ int64, symbol string, drawing Drawing) error {
	store.symbol, store.saved = symbol, drawing
	store.saves++
	return nil
}

func points(count int) []Point {
	result := make([]Point, count)
	for i := range result {
		result[i] = Point{Time: time.Date(2026, time.March, 1+i, 0, 0, 0, 0, time.UTC), Price: float64(i)}
	}
	return result
}

func TestSaveStoresOnlyValidDrawings(t *testing.T) {
	t.Parallel()
	at := func(value time.Time) func(*Drawing) {
		return func(drawing *Drawing) { drawing.Points[1].Time = value }
	}
	price := func(value float64) func(*Drawing) {
		return func(drawing *Drawing) { drawing.Points[1].Price = value }
	}
	kind := func(kind Kind, count int) func(*Drawing) {
		return func(drawing *Drawing) { drawing.Kind, drawing.Points = kind, points(count) }
	}
	intervals := func(intervals ...market.CandleInterval) func(*Drawing) {
		return func(drawing *Drawing) { drawing.Intervals = intervals }
	}
	for _, test := range []struct {
		name   string
		change func(*Drawing)
		valid  bool
	}{
		{"segment", func(*Drawing) {}, true},
		{"horizontal line", kind(HorizontalLine, 1), true},
		{"ray", kind(Ray, 2), true},
		{"triangle pattern", kind(TrianglePattern, 4), true},
		{"fib retracement", kind(FibRetracement, 2), true},
		{"negative price", price(-1.5), true},
		{"time after the last candle", at(time.Date(2060, time.January, 1, 0, 0, 0, 0, time.UTC)), true},
		{"horizontal line of two points", kind(HorizontalLine, 2), false},
		{"triangle pattern of three points", kind(TrianglePattern, 3), false},
		{"no points", kind(Segment, 0), false},
		{"unknown kind", kind("circle", 1), false},
		{"NaN price", price(math.NaN()), false},
		{"infinite price", price(math.Inf(-1)), false},
		{"zero time", at(time.Time{}), false},
		{"far future", at(time.Date(9999, time.January, 1, 0, 0, 0, 0, time.UTC)), false},
		{"unknown color", func(drawing *Drawing) { drawing.Color = "pink" }, false},
		{"zero width", func(drawing *Drawing) { drawing.Width = 0 }, false},
		{"too wide", func(drawing *Drawing) { drawing.Width = 5 }, false},
		{"no intervals", intervals(), false},
		{"unknown interval", intervals(market.IntervalHour, "4h"), false},
		{"repeated interval", intervals(market.IntervalDay, market.IntervalHour, market.IntervalDay), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &storeFake{}
			service, err := New(store)
			if err != nil {
				t.Fatal(err)
			}
			drawing := Drawing{Kind: Segment, Points: points(2), Color: Blue, Width: 2, Intervals: market.CandleIntervals()}
			test.change(&drawing)
			_, err = service.Save(t.Context(), 7, "btcusdt", drawing)
			if test.valid {
				if err != nil || store.saves != 1 || store.symbol != "BTCUSDT" {
					t.Fatalf("Save() = %v with %d saves of %q, want one of BTCUSDT", err, store.saves, store.symbol)
				}
				return
			}
			var invalid *InvalidError
			if !errors.As(err, &invalid) || store.saves != 0 {
				t.Fatalf("Save() = %v with %d saves, want an InvalidError and none", err, store.saves)
			}
		})
	}
}

func TestSaveSortsIntervals(t *testing.T) {
	t.Parallel()
	store := &storeFake{}
	service, err := New(store)
	if err != nil {
		t.Fatal(err)
	}
	given := []market.CandleInterval{market.IntervalMonth, market.IntervalHour, market.IntervalWeek}
	saved, err := service.Save(t.Context(), 7, "BTCUSDT", Drawing{Kind: Segment, Points: points(2), Color: Blue, Width: 2, Intervals: given})
	if err != nil {
		t.Fatal(err)
	}
	want := []market.CandleInterval{market.IntervalHour, market.IntervalWeek, market.IntervalMonth}
	if !slices.Equal(saved.Intervals, want) || !slices.Equal(store.saved.Intervals, want) {
		t.Fatalf("Save() returned intervals %v and stored %v, want %v", saved.Intervals, store.saved.Intervals, want)
	}
}
