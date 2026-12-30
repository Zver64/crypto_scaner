// Package pivot provides the swing indicator TA-Lib lacks: confirmed pivot
// highs and lows, as TradingView calculates them (ta.pivothigh and
// ta.pivotlow).
package pivot

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"crypto-scanner/internal/indicator"
)

const (
	// Type is the registry identifier of the pivot highs and lows.
	Type indicator.Type = "pivot"
	// group lists the module in the indicator picker.
	group = "Pivots"
	// maxSide bounds the candles a pivot is compared with on either side,
	// which every candle of a backtest compares again.
	maxSide = 20
)

// sides are the TradingView pivot lookbacks: the candles before and after a
// pivot that it must stand out from.
var sides = []param{
	{key: "left", title: "Pivot Lookback Left", description: "Candles before a pivot", minimum: 1, maximum: maxSide, defaultValue: 5},
	{key: "right", title: "Pivot Lookback Right", description: "Candles after a pivot, which confirm it", minimum: 1, maximum: maxSide, defaultValue: 5},
}

const (
	// sourceKey is the parameter choosing the series pivots are found in.
	sourceKey = "source"
	// highAndLow is its default: pivot highs of the high and pivot lows of
	// the low.
	highAndLow = -1
)

// New returns the pivot high and low module.
func New() indicator.Implementation { return pivots{} }

// pivots reports the value of a pivot high and of a pivot low on the candle
// that confirms it, right candles after the pivot, and is empty on every
// other candle. Pivot highs are found in the high and pivot lows in the low,
// or both in the source when one is chosen.
type pivots struct{}

func (pivots) Describe() indicator.Descriptor {
	return indicator.Descriptor{
		Type: Type, Title: "Pivot High/Low", Group: group, Overlay: true,
		Inputs: []string{"high", "low"},
		Parameters: append(describe(sides), indicator.ParameterDescriptor{
			Key: sourceKey, Title: "Source", Description: "Series the pivots are found in", Kind: indicator.ParameterSource,
			Default: highAndLow,
			Choices: append([]indicator.Choice{{Value: highAndLow, Title: "High and low"}}, indicator.FieldChoices()...),
		}),
		Outputs: []indicator.OutputDescriptor{
			{Name: "high", Style: indicator.OutputMarkerAbove, Sparse: true},
			{Name: "low", Style: indicator.OutputMarkerBelow, Sparse: true},
		},
	}
}

// parse reads the sides and the names of the series pivot highs and pivot
// lows are found in.
func (pivots) parse(parameters indicator.Parameters) (left, right int, inputs []string, err error) {
	inputs = []string{"high", "low"}
	if raw, chosen := parameters[sourceKey]; chosen {
		if value, err := indicator.ParseNumber(raw); err != nil || value != highAndLow {
			inputs = []string{sourceKey, sourceKey}
		}
		parameters = maps.Clone(parameters)
		delete(parameters, sourceKey)
	}
	values, err := parse(sides, parameters)
	if err != nil {
		return 0, 0, nil, err
	}
	return values[0], values[1], inputs, nil
}

func (m pivots) Normalize(parameters indicator.Parameters) (indicator.Parameters, error) {
	left, right, _, err := m.parse(parameters)
	if err != nil {
		return nil, err
	}
	return canonical(sides, []int{left, right}), nil
}

func (m pivots) Fields(parameters indicator.Parameters) ([]string, error) {
	_, _, inputs, err := m.parse(parameters)
	if err != nil {
		return nil, err
	}
	return slices.Compact(inputs), nil
}

// Lookback is the candles a value depends on besides its own: the left
// candles before the pivot and the right after it.
func (m pivots) Lookback(parameters indicator.Parameters) (int, error) {
	left, right, _, err := m.parse(parameters)
	if err != nil {
		return 0, err
	}
	return left + right, nil
}

func (m pivots) Calculate(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, error) {
	result, _, err := m.Open(parameters, inputs)
	return result, err
}

func (m pivots) Open(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, indicator.Stream, error) {
	left, right, names, err := m.parse(parameters)
	if err != nil {
		return indicator.Result{}, nil, err
	}
	series, err := indicator.ReadInputs(inputs, names)
	if err != nil {
		return indicator.Result{}, nil, fmt.Errorf("%w: %w", indicator.ErrInvalidRequest, err)
	}
	highs, lows := series[0], series[1]
	return indicator.Result{Outputs: indicator.Outputs{
		"high": confirmations(highs, left, right, isHigh),
		"low":  confirmations(lows, left, right, isLow),
	}}, &pivotStream{names: names, left: left, right: right, highs: ending(highs, left+right), lows: ending(lows, left+right)}, nil
}

// pivotStream continues pivots.
type pivotStream struct {
	names       []string
	left, right int
	// highs and lows are the values the next candle can confirm a pivot
	// among: the last left and right ones, or fewer when there are not as
	// many.
	highs, lows []float64
}

func (stream *pivotStream) Peek(inputs indicator.Values) (indicator.Values, error) {
	values, _, _, err := stream.next(inputs)
	return values, err
}

func (stream *pivotStream) Update(inputs indicator.Values) (indicator.Values, error) {
	values, highs, lows, err := stream.next(inputs)
	if err != nil {
		return nil, err
	}
	stream.highs, stream.lows = ending(highs, stream.left+stream.right), ending(lows, stream.left+stream.right)
	return values, nil
}

// next returns the outputs of the next candle, and the highs and lows with
// those of the candle.
func (stream *pivotStream) next(inputs indicator.Values) (outputs indicator.Values, highs, lows []float64, err error) {
	values, err := indicator.ReadValues(inputs, stream.names)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %w", indicator.ErrInvalidRequest, err)
	}
	highs, lows = followedBy(stream.highs, values[0]), followedBy(stream.lows, values[1])
	return indicator.Values{
		"high": confirmation(highs, stream.left, stream.right, isHigh),
		"low":  confirmation(lows, stream.left, stream.right, isLow),
	}, highs, lows, nil
}

// ending returns the last count of values, or all when there are fewer.
func ending(values []float64, count int) []float64 { return values[max(0, len(values)-count):] }

// followedBy returns values and next after them in a new list.
func followedBy(values []float64, next float64) []float64 {
	return append(slices.Clip(values), next)
}

// confirmation is the value of the pivot the last of values, at most left and
// right others before it, confirms; it is empty when it confirms none.
func confirmation(values []float64, left, right int, pivot func(values []float64, at, left, right int) bool) float64 {
	if len(values) <= left+right || !pivot(values, left, left, right) {
		return math.NaN()
	}
	return values[left]
}

// confirmations holds, from the first candle that can confirm a pivot, the
// value of each pivot on the candle right after it and nothing elsewhere.
func confirmations(values []float64, left, right int, pivot func(values []float64, at, left, right int) bool) indicator.Series {
	series := indicator.Series{Offset: left + right, Values: []float64{}}
	for range max(0, len(values)-series.Offset) {
		series.Values = append(series.Values, math.NaN())
	}
	for _, at := range confirmed(values, left, right, pivot) {
		series.Values[at-left] = values[at]
	}
	return series
}

// confirmed lists the pivots of values in order, positions with left valid
// candles before them and right after them.
func confirmed(values []float64, left, right int, pivot func(values []float64, at, left, right int) bool) []int {
	var result []int
	for at := left; at+right < len(values); at++ {
		if pivot(values, at, left, right) {
			result = append(result, at)
		}
	}
	return result
}

// isHigh reports a pivot high at at the way ta.pivothigh finds it: no candle
// before it is higher and every candle after it is lower, so of equal highs
// the latest becomes the pivot.
func isHigh(values []float64, at, left, right int) bool {
	for index := at - left; index < at; index++ {
		if values[index] > values[at] {
			return false
		}
	}
	for index := at + 1; index <= at+right; index++ {
		if values[index] >= values[at] {
			return false
		}
	}
	return true
}

// isLow mirrors isHigh, as ta.pivotlow does.
func isLow(values []float64, at, left, right int) bool {
	for index := at - left; index < at; index++ {
		if values[index] < values[at] {
			return false
		}
	}
	for index := at + 1; index <= at+right; index++ {
		if values[index] <= values[at] {
			return false
		}
	}
	return true
}

// param is one integer parameter of these modules.
type param struct {
	key          string
	title        string
	description  string
	minimum      int
	maximum      int
	defaultValue int
}

func describe(params []param) []indicator.ParameterDescriptor {
	result := make([]indicator.ParameterDescriptor, len(params))
	for index, p := range params {
		result[index] = indicator.ParameterDescriptor{
			Key: p.key, Title: p.title, Description: p.description, Kind: indicator.ParameterInteger,
			Default: float64(p.defaultValue), Minimum: float64(p.minimum), Maximum: float64(p.maximum),
		}
	}
	return result
}

func canonical(params []param, values []int) indicator.Parameters {
	result := make(indicator.Parameters, len(params))
	for index, p := range params {
		result[p.key] = values[index]
	}
	return result
}

// parse validates parameters and returns them in params order with defaults
// for omitted keys.
func parse(params []param, parameters indicator.Parameters) ([]int, error) {
	for key := range parameters {
		if !slices.ContainsFunc(params, func(p param) bool { return p.key == key }) {
			return nil, fmt.Errorf("%w: no parameter %q", indicator.ErrInvalidRequest, key)
		}
	}
	values := make([]int, len(params))
	for index, p := range params {
		raw, exists := parameters[p.key]
		if !exists {
			values[index] = p.defaultValue
			continue
		}
		value, err := indicator.ParseNumber(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %s %w", indicator.ErrInvalidRequest, p.key, err)
		}
		if math.Trunc(value) != value || value < float64(p.minimum) || value > float64(p.maximum) {
			return nil, fmt.Errorf("%w: %s must be an integer between %d and %d", indicator.ErrInvalidRequest, p.key, p.minimum, p.maximum)
		}
		values[index] = int(value)
	}
	return values, nil
}
