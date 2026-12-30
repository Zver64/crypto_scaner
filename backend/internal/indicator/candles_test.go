package indicator_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/indicator/candle"
	"crypto-scanner/internal/indicator/pivot"
	"crypto-scanner/internal/indicator/talib"
	"crypto-scanner/internal/market"
)

// The candles after an opened history have the values a calculation over the
// history and those candles gives, for every indicator: after a long history,
// while the indicator warms up, and after a gap, however often the forming
// candle changes and however many candles close.
func TestOpenRangeContinuesTheHistoryLikeTheWholeRange(t *testing.T) {
	registry := everyIndicator(t)
	all := randomCandles(700)
	// The history from the gap on is a run of its own.
	gapped := slices.Concat(all[:400], all[401:])
	selections := []indicator.Selection{{Type: candle.Type}}
	for _, descriptor := range registry.Descriptors() {
		selections = append(selections, indicator.Selection{Type: descriptor.Type})
	}
	of := func(source indicator.Type, output string) map[string]any {
		return indicator.Source{Selection: indicator.Selection{Type: source}, Output: output}.Value()
	}
	selections = append(selections,
		indicator.Selection{Type: "sma", Parameters: indicator.Parameters{"period": 9, "source": of("rsi", "rsi")}},
		indicator.Selection{Type: "correl", Parameters: indicator.Parameters{"source_0": of("rsi", "rsi"), "source_1": of("ema", "ema")}},
		indicator.Selection{Type: "correl", Parameters: indicator.Parameters{"source_0": of("ema", "ema"), "source_1": of("rsi", "rsi")}},
		indicator.Selection{Type: pivot.Type, Parameters: indicator.Parameters{"source": of("rsi", "rsi")}},
		indicator.Selection{Type: pivot.DivergenceType, Parameters: indicator.Parameters{"pivots": 1, "left": 2, "right": 2}},
	)
	values := 0
	for _, selection := range selections {
		t.Run(selection.Key(), func(t *testing.T) {
			lookback, err := registry.Lookback(selection.Type, selection.Parameters)
			if err != nil {
				t.Fatal(err)
			}
			lengths := []int{0, 1, max(0, lookback-1), lookback, lookback + 1, 400 + lookback, 400 + lookback + 1}
			for length := 660; length < len(gapped); length++ {
				lengths = append(lengths, length)
			}
			for _, length := range lengths {
				opened, stream, err := registry.OpenRange(indicator.NewHistory(market.IntervalHour, gapped[:length]), 0, selection)
				if err != nil {
					t.Fatal(err)
				}
				calculated, err := registry.CalculateRange(indicator.NewHistory(market.IntervalHour, gapped[:length]), 0, length, selection)
				if err != nil {
					t.Fatal(err)
				}
				requireEqualOutputs(t, opened, calculated)
				for _, move := range []float64{1.01, 0.99, 1} {
					forming := gapped[length]
					forming.Close *= move
					forming.High, forming.Low = max(forming.High, forming.Close), min(forming.Low, forming.Close)
					got, err := stream.Peek(&forming)
					if err != nil {
						t.Fatal(err)
					}
					if length > 0 && gapped[length].OpenTime.Sub(gapped[length-1].OpenTime) > time.Hour {
						continue // A stream only continues a history.
					}
					want, err := registry.CalculateRange(indicator.NewHistory(market.IntervalHour, append(slices.Clone(gapped[:length]), forming)), 0, length+1, selection)
					if err != nil {
						t.Fatal(err)
					}
					values += requireValuesAt(t, got, want, length)
				}
			}

			const closed = 400
			whole, err := registry.CalculateRange(indicator.NewHistory(market.IntervalHour, gapped[:closed]), 0, closed, selection)
			if err != nil {
				t.Fatal(err)
			}
			for _, length := range []int{0, 1, lookback, lookback + 1, closed - 50} {
				if length > closed {
					continue
				}
				_, stream, err := registry.OpenRange(indicator.NewHistory(market.IntervalHour, gapped[:length]), 0, selection)
				if err != nil {
					t.Fatal(err)
				}
				for at := length; at < closed; at++ {
					forming := gapped[at]
					forming.High, forming.Close = forming.High*1.01, forming.High*1.01
					if _, err := stream.Peek(&forming); err != nil {
						t.Fatal(err)
					}
					got, err := stream.Update(&gapped[at])
					if err != nil {
						t.Fatal(err)
					}
					values += requireValuesAt(t, got, whole, at)
				}
			}
		})
	}
	if values == 0 {
		t.Fatal("no value was compared")
	}
}

// requireValuesAt requires got to be the values of the outputs want at the
// candle at, and returns how many there are.
func requireValuesAt(t *testing.T, got indicator.Values, want []indicator.OutputRuns, at int) int {
	t.Helper()
	values := 0
	for _, output := range want {
		value := math.NaN()
		if run := output.Runs[len(output.Runs)-1]; at >= run.Offset && at < run.Offset+len(run.Values) {
			value = run.Values[at-run.Offset]
		}
		if !same(got[output.Name], value) {
			t.Fatalf("%s at the candle %d = %v, want %v", output.Name, at, got[output.Name], value)
		}
		if !math.IsNaN(value) {
			values++
		}
	}
	return values
}

func requireEqualOutputs(t *testing.T, got, want []indicator.OutputRuns) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(left, right indicator.OutputRuns) bool {
		return left.Name == right.Name && slices.EqualFunc(left.Runs, right.Runs, func(left, right indicator.Series) bool {
			return left.Offset == right.Offset && slices.EqualFunc(left.Values, right.Values, same)
		})
	}) {
		t.Fatal("the opened history differs from the calculated one")
	}
}

// same reports equal values, or two empty ones.
func same(left, right float64) bool {
	return left == right || math.IsNaN(left) && math.IsNaN(right)
}

// everyIndicator registers every indicator of the application.
func everyIndicator(t *testing.T) *indicator.Registry {
	t.Helper()
	modules := talib.New()
	rsi := modules[slices.IndexFunc(modules, func(module indicator.Implementation) bool { return module.Describe().Type == talib.RSIType })]
	registry, err := indicator.NewRegistry(append(modules, candle.New(), pivot.New(), pivot.NewDivergence(rsi))...)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

// randomCandles is a random walk of hourly candles.
func randomCandles(count int) []market.Candle {
	random := rand.New(rand.NewPCG(3, 4))
	candles, price := make([]market.Candle, count), 100.0
	for i := range candles {
		closing := price * math.Exp(random.NormFloat64()*0.01)
		volume := 1000 * math.Exp(random.NormFloat64())
		candles[i] = market.Candle{
			OpenTime: time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC), Open: price, Close: closing,
			High: max(price, closing) * (1 + 0.005*random.Float64()), Low: min(price, closing) * (1 - 0.005*random.Float64()),
			Volume: volume, QuoteAssetVolume: volume * closing, TradeCount: int64(volume),
		}
		price = closing
	}
	return candles
}

func TestCalculateRangeDoesNotWarmAcrossGaps(t *testing.T) {
	registry, _ := indicator.NewRegistry(talib.New()...)
	candles := randomCandles(17)
	candles = slices.Delete(candles, 8, 9)
	outputs, err := registry.CalculateRange(indicator.NewHistory(market.IntervalHour, candles), 0, len(candles), indicator.Selection{Type: talib.RSIType, Parameters: indicator.Parameters{"period": 14}})
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range outputs[0].Runs {
		if len(run.Values) != 0 {
			t.Fatal("RSI warmed across a missing hour")
		}
	}
}
