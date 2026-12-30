package chart

import (
	"math"
	"slices"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
)

// calculation is the indicators of a chart calculated over its closed candles.
// The forming candle and every candle that closes are calculated alone; any
// other change of the closed candles or of the indicators needs a new
// calculation.
type calculation struct {
	interval   market.CandleInterval
	indicators []Calculated
	// streams continue each of the indicators after candles.
	streams []*indicator.CandleStream
	// candles are the calculated candles, and origin and warmup those of
	// their history: the series start at the first candle of the range.
	candles        []market.Candle
	origin, warmup int
}

// calculate runs each indicator over its own Window of warm-up before the
// origin of closed, so its values do not depend on the other indicators. The
// indicators are named by their position.
func (service *Service) calculate(interval market.CandleInterval, closed *history, configs []indicator.Selection) (*calculation, error) {
	// The indicators share the history, which converts each candle field once
	// for all of them.
	prepared := indicator.NewHistory(interval, closed.candles)
	result := &calculation{
		interval: interval, indicators: make([]Calculated, len(configs)), streams: make([]*indicator.CandleStream, len(configs)),
		candles: closed.candles, origin: closed.origin, warmup: closed.warmup,
	}
	for index, config := range configs {
		window, err := service.indicators.Window(config)
		if err != nil {
			return nil, err
		}
		outputs, stream, err := service.indicators.OpenRange(prepared, max(0, closed.origin-(window-1)), config)
		if err != nil {
			return nil, err
		}
		series := make(map[string][]float64, len(outputs))
		for _, output := range outputs {
			series[output.Name] = aligned(output.Runs, closed.warmup, len(closed.shown()))
		}
		result.indicators[index], result.streams[index] = Calculated{ID: indicatorID(index), Selection: config, Series: series}, stream
	}
	return result, nil
}

// aligned returns the values of runs at each of count candles from the index
// first of their history on, NaN where there is none, with room for one more.
func aligned(runs []indicator.Series, first, count int) []float64 {
	values := make([]float64, count, count+1)
	for i := range values {
		values[i] = math.NaN()
	}
	for _, run := range runs {
		if start := run.Offset - first; start >= 0 {
			copy(values[min(start, count):], run.Values)
		} else {
			copy(values, run.Values[min(-start, len(run.Values)):])
		}
	}
	return values
}

// continuedBy reports whether closed is the calculated candles, perhaps
// followed by others without a gap, and configs are the calculated indicators.
func (calculated *calculation) continuedBy(closed *history, configs []indicator.Selection) bool {
	count := len(calculated.candles)
	if count > len(closed.candles) || calculated.origin != closed.origin || calculated.warmup > closed.warmup ||
		!slices.EqualFunc(calculated.candles, closed.candles[:count], sameInputs) ||
		!slices.EqualFunc(calculated.indicators, configs, func(item Calculated, config indicator.Selection) bool { return sameSelection(item.Selection, config) }) {
		return false
	}
	for index := max(1, count); index < len(closed.candles); index++ {
		if !calculated.interval.NextOpenTime(closed.candles[index-1].OpenTime).Equal(closed.candles[index].OpenTime) {
			return false
		}
	}
	return true
}

// sameInputs reports candles indicators calculate the same from.
func sameInputs(left, right market.Candle) bool {
	return left.OpenTime.Equal(right.OpenTime) && left.Open == right.Open && left.High == right.High && left.Low == right.Low && left.Close == right.Close &&
		left.Volume == right.Volume && left.QuoteAssetVolume == right.QuoteAssetVolume && left.TradeCount == right.TradeCount
}

// advance calculates the candles closed has after the calculated ones, which
// it continues. A failure leaves the calculation unusable.
func (calculated *calculation) advance(closed *history) error {
	for index := range calculated.indicators {
		series := calculated.indicators[index].Series
		for name, values := range series {
			series[name] = values[:len(calculated.candles)-calculated.warmup]
		}
		for position := len(calculated.candles); position < len(closed.candles); position++ {
			values, err := calculated.streams[index].Update(&closed.candles[position])
			if err != nil {
				return err
			}
			for name, value := range values {
				series[name] = append(series[name], value)
			}
		}
		for name, values := range series {
			series[name] = values[closed.warmup-calculated.warmup:]
		}
	}
	calculated.candles, calculated.warmup = closed.candles, closed.warmup
	return nil
}

// followedBy returns the indicators at the candles of the range followed by
// the forming one unless it is nil. They stay valid until the next call.
func (calculated *calculation) followedBy(forming *market.Candle) ([]Calculated, error) {
	for index, item := range calculated.indicators {
		for name, values := range item.Series {
			item.Series[name] = values[:len(calculated.candles)-calculated.warmup]
		}
		if forming == nil {
			continue
		}
		values, err := calculated.streams[index].Peek(forming)
		if err != nil {
			return nil, err
		}
		for name, value := range values {
			item.Series[name] = append(item.Series[name], value)
		}
	}
	return calculated.indicators, nil
}
