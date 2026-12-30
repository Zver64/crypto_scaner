package indicator

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"crypto-scanner/internal/market"
)

// CandleFields are the candle fields indicators can read, in display order.
var CandleFields = []string{"open", "high", "low", "close", "volume", "quote_volume", "trades"}

// FieldChoices are the candle fields as the choices of a source parameter,
// valued by their position in CandleFields.
func FieldChoices() []Choice {
	titles := map[string]string{
		"open": "Open", "high": "High", "low": "Low", "close": "Close", "volume": "Volume",
		"quote_volume": "Quote Volume", "trades": "Trades",
	}
	choices := make([]Choice, len(CandleFields))
	for index, field := range CandleFields {
		choices[index] = Choice{Value: index, Title: titles[field], Name: field}
	}
	return choices
}

// PriceField reports whether field is on the candle price scale.
func PriceField(field string) bool {
	switch field {
	case "open", "high", "low", "close":
		return true
	}
	return false
}

// Selection identifies an algorithm and its parameters independently of a chart.
type Selection struct {
	Type       Type
	Parameters Parameters
}

// History is a chronological candle history of one interval prepared for
// calculations over many of its windows: its contiguous runs are found once,
// and each candle field is converted once, when first read. It is not safe
// for concurrent use, and its candles must not change.
type History struct {
	interval market.CandleInterval
	candles  []market.Candle
	// breaks are the ascending indexes of the candles that do not open one
	// interval after the candle before them.
	breaks []int
	// fields are the converted candle fields by name.
	fields map[string][]float64
}

// NewHistory prepares candles, chronological candles of interval.
func NewHistory(interval market.CandleInterval, candles []market.Candle) *History {
	history := &History{interval: interval, candles: candles, fields: map[string][]float64{}}
	for i := 1; i < len(candles); i++ {
		if !interval.NextOpenTime(candles[i-1].OpenTime).Equal(candles[i].OpenTime) {
			history.breaks = append(history.breaks, i)
		}
	}
	return history
}

// OpenTime is the open time of the candle at index.
func (history *History) OpenTime(index int) time.Time { return history.candles[index].OpenTime }

// field returns the values of the candle field name of every candle.
func (history *History) field(name string) []float64 {
	if values, ok := history.fields[name]; ok {
		return values
	}
	values := make([]float64, len(history.candles))
	for i := range history.candles {
		values[i] = fieldOf(&history.candles[i], name)
	}
	history.fields[name] = values
	return values
}

// fieldOf returns the candle field name of candle.
func fieldOf(candle *market.Candle, name string) float64 {
	switch name {
	case "open":
		return candle.Open
	case "high":
		return candle.High
	case "low":
		return candle.Low
	case "close":
		return candle.Close
	case "volume":
		return candle.Volume
	case "quote_volume":
		return candle.QuoteAssetVolume
	case "trades":
		return float64(candle.TradeCount)
	}
	return 0
}

// OutputRuns are the values of one named output, one Series per contiguous
// run of the calculated candles, in order. The Offset of each is the index in
// the history of the candle of its first value.
type OutputRuns struct {
	Name string
	Runs []Series
}

// CalculateRange calculates selection over the candles of history from index
// from through to−1, each contiguous run on its own, so no warm-up spans a
// gap, and returns its outputs sorted by name. The values must not be
// modified.
func (r *Registry) CalculateRange(history *History, from, to int, selection Selection) ([]OutputRuns, error) {
	outputs, _, err := r.calculateRange(history, from, to, selection, false)
	return outputs, err
}

// CandleStream is a Stream over candles. Each candle opens one interval after
// the last one of the history, or is the first candle of an empty one.
type CandleStream struct {
	stream Stream
	// fields are the candle fields the stream reads.
	fields []string
}

// Peek calculates the outputs of the candle after the history.
func (stream *CandleStream) Peek(candle *market.Candle) (Values, error) {
	return stream.stream.Peek(stream.inputs(candle))
}

// Update is Peek that also adds the candle to the history.
func (stream *CandleStream) Update(candle *market.Candle) (Values, error) {
	return stream.stream.Update(stream.inputs(candle))
}

func (stream *CandleStream) inputs(candle *market.Candle) Values {
	values := make(Values, len(stream.fields))
	for _, field := range stream.fields {
		values[field] = fieldOf(candle, field)
	}
	return values
}

// OpenRange is CalculateRange through the end of history that also returns the
// stream continuing it: the outputs of the candles after the history are what
// CalculateRange returns for them over the history from from on and them.
func (r *Registry) OpenRange(history *History, from int, selection Selection) ([]OutputRuns, *CandleStream, error) {
	return r.calculateRange(history, from, len(history.candles), selection, true)
}

func (r *Registry) calculateRange(history *History, from, to int, selection Selection, open bool) ([]OutputRuns, *CandleStream, error) {
	fields, err := r.Fields(selection)
	if err != nil {
		return nil, nil, err
	}
	if len(fields) == 0 {
		return nil, nil, fmt.Errorf("indicator %q has no inputs", selection.Type)
	}
	starts := []int{from}
	first, _ := slices.BinarySearch(history.breaks, from+1)
	for _, index := range history.breaks[first:] {
		if index >= to {
			break
		}
		starts = append(starts, index)
	}
	starts = append(starts, to)
	byName := map[string][]Series{}
	var stream Stream
	for run := 0; run+1 < len(starts); run++ {
		start, end := starts[run], starts[run+1]
		inputs := make(Inputs, len(fields))
		for _, field := range fields {
			inputs[field] = history.field(field)[start:end:end]
		}
		// The candles after the history continue the last run.
		last := run+2 == len(starts)
		calculated, following, err := r.calculate(Request{Type: selection.Type, Parameters: selection.Parameters, Inputs: inputs}, open && last)
		if err != nil {
			return nil, nil, err
		}
		stream = following
		for name, output := range calculated.Outputs {
			if len(output.Values) > 0 && (output.Offset >= end-start || len(output.Values) > end-start-output.Offset) {
				return nil, nil, fmt.Errorf("indicator %q output %q exceeds candle input", selection.Type, name)
			}
			byName[name] = append(byName[name], Series{Offset: start + output.Offset, Values: output.Values})
		}
	}
	outputs := make([]OutputRuns, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		outputs = append(outputs, OutputRuns{Name: name, Runs: byName[name]})
	}
	if !open {
		return outputs, nil, nil
	}
	return outputs, &CandleStream{stream: stream, fields: fields}, nil
}
