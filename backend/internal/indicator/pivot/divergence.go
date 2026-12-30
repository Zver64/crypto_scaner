package pivot

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"crypto-scanner/internal/indicator"
)

const (
	// DivergenceType is the registry identifier of the RSI divergences.
	DivergenceType indicator.Type = "divergence"
	// rsiPeriod is the RSI of TradingView's RSI Divergence Indicator.
	rsiPeriod = 14
	// minBetween and maxBetween bound the candles between two pivots that
	// form a divergence.
	minBetween, maxBetween = 5, 60
	// pivotsKey is the parameter choosing the series the pivots are found
	// in: the RSI (pivotsRSI, the default) or the price (pivotsPrice), the
	// low for pivot lows and the high for pivot highs.
	pivotsKey              = "pivots"
	pivotsRSI, pivotsPrice = 0, 1
)

// pivotsChoices are the values of the pivots parameter, which calls write by
// name.
var pivotsChoices = []indicator.Choice{
	{Value: pivotsRSI, Title: "RSI", Name: "rsi"},
	{Value: pivotsPrice, Title: "Price", Name: "price"},
}

// NewDivergence returns the regular RSI divergences of TradingView's RSI
// Divergence Indicator. rsi is the registered RSI module, which calculates
// the RSI 14 of the close, so the RSI is the one rsi("1h") reads.
func NewDivergence(rsi indicator.Implementation) indicator.Implementation {
	return divergences{rsi: rsi}
}

// divergences reports, on the candle that confirms a pivot low, the RSI at
// that pivot when the RSI makes a higher low and the price a lower low than
// at the pivot low before (bull), and likewise for pivot highs, a lower RSI
// high and a higher price high (bear), when 5 to 60 candles lie between the
// two pivots; both are empty on every other candle. The pivots are those of
// the RSI, or of the price (pivot lows of the low and pivot highs of the
// high). Each is the rule over pivot_low and pivot_high of rsi("1h"), or of
// the price, in docs/strategy-language.md. bull_bars and bear_bars hold,
// beside them, the candles from the earlier pivot to the later one, where
// charts start the line to the marker.
type divergences struct {
	rsi indicator.Implementation
}

func (divergences) Describe() indicator.Descriptor {
	return indicator.Descriptor{
		Type: DivergenceType, Title: "RSI Divergence", Group: group, Unstable: true,
		Inputs: []string{"close", "high", "low"},
		Parameters: append(describe(sides), indicator.ParameterDescriptor{
			Key: pivotsKey, Title: "Pivots in", Description: "Series the pivots are found in: the RSI, or the low and the high", Kind: indicator.ParameterChoice,
			Default: pivotsRSI, Choices: slices.Clone(pivotsChoices),
		}),
		Outputs: []indicator.OutputDescriptor{
			{Name: "bull", Style: indicator.OutputMarkerBelow, Sparse: true},
			{Name: "bear", Style: indicator.OutputMarkerAbove, Sparse: true},
			{Name: "rsi", Style: indicator.OutputLine},
			{Name: "bull_bars", Style: indicator.OutputValue, Sparse: true},
			{Name: "bear_bars", Style: indicator.OutputValue, Sparse: true},
		},
	}
}

// parse reads the sides and the choice of the series the pivots are found
// in.
func (divergences) parse(parameters indicator.Parameters) (left, right, in int, err error) {
	in = pivotsRSI
	if raw, chosen := parameters[pivotsKey]; chosen {
		value, err := indicator.ParseNumber(raw)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("%w: %s %w", indicator.ErrInvalidRequest, pivotsKey, err)
		}
		if !slices.ContainsFunc(pivotsChoices, func(choice indicator.Choice) bool { return float64(choice.Value) == value }) {
			return 0, 0, 0, fmt.Errorf("%w: %s must be one of its choices", indicator.ErrInvalidRequest, pivotsKey)
		}
		in = int(value)
		parameters = maps.Clone(parameters)
		delete(parameters, pivotsKey)
	}
	values, err := parse(sides, parameters)
	if err != nil {
		return 0, 0, 0, err
	}
	return values[0], values[1], in, nil
}

func (m divergences) Normalize(parameters indicator.Parameters) (indicator.Parameters, error) {
	left, right, in, err := m.parse(parameters)
	if err != nil {
		return nil, err
	}
	result := canonical(sides, []int{left, right})
	result[pivotsKey] = in
	return result, nil
}

func (m divergences) Fields(parameters indicator.Parameters) ([]string, error) {
	if _, _, _, err := m.parse(parameters); err != nil {
		return nil, err
	}
	return []string{"close", "high", "low"}, nil
}

// Lookback is that of the RSI followed by that of its pivots, as for
// pivot_low("1h", left, right, rsi("1h")), so both see the same RSI. Pivots
// of the price are found among the candles with an RSI as well, so every
// pivot has one.
func (m divergences) Lookback(parameters indicator.Parameters) (int, error) {
	left, right, _, err := m.parse(parameters)
	if err != nil {
		return 0, err
	}
	lookback, err := m.rsi.Lookback(rsiParameters())
	if err != nil {
		return 0, err
	}
	return lookback + left + right, nil
}

func (m divergences) Calculate(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, error) {
	result, _, err := m.open(parameters, inputs, func(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, indicator.Stream, error) {
		result, err := m.rsi.Calculate(parameters, inputs)
		return result, nil, err
	})
	return result, err
}

func (m divergences) Open(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, indicator.Stream, error) {
	return m.open(parameters, inputs, m.rsi.Open)
}

// open is Open over the RSI openRSI calculates.
func (m divergences) open(parameters indicator.Parameters, inputs indicator.Inputs, openRSI func(indicator.Parameters, indicator.Inputs) (indicator.Result, indicator.Stream, error)) (indicator.Result, indicator.Stream, error) {
	left, right, in, err := m.parse(parameters)
	if err != nil {
		return indicator.Result{}, nil, err
	}
	fields := []string{"close", "high", "low"}
	series, err := indicator.ReadInputs(inputs, fields)
	if err != nil {
		return indicator.Result{}, nil, fmt.Errorf("%w: %w", indicator.ErrInvalidRequest, err)
	}
	calculated, streamRSI, err := openRSI(rsiParameters(), indicator.Inputs{"source": series[0]})
	if err != nil {
		return indicator.Result{}, nil, err
	}
	rsi := calculated.Outputs["rsi"]
	// The prices at the RSI values.
	start := min(rsi.Offset, len(series[0]))
	lows := side{rsi: rsi.Values, prices: series[2][start:], inPrices: in == pivotsPrice, left: left, right: right, pivot: isLow, diverges: bullish}
	highs := side{rsi: rsi.Values, prices: series[1][start:], inPrices: in == pivotsPrice, left: left, right: right, pivot: isHigh, diverges: bearish}
	bull, bullBars, lastLow := lows.divergences(rsi.Offset)
	bear, bearBars, lastHigh := highs.divergences(rsi.Offset)
	return indicator.Result{Outputs: indicator.Outputs{
		"bull": bull, "bear": bear, "rsi": rsi,
		"bull_bars": bullBars, "bear_bars": bearBars,
	}}, &divergenceStream{fields: fields, rsi: streamRSI, lows: lows.stream(lastLow), highs: highs.stream(lastHigh)}, nil
}

// divergenceStream continues divergences.
type divergenceStream struct {
	fields      []string
	rsi         indicator.Stream
	lows, highs sideStream
}

func (stream *divergenceStream) Peek(inputs indicator.Values) (indicator.Values, error) {
	outputs, _, _, err := stream.next(inputs, indicator.Stream.Peek)
	return outputs, err
}

func (stream *divergenceStream) Update(inputs indicator.Values) (indicator.Values, error) {
	outputs, lows, highs, err := stream.next(inputs, indicator.Stream.Update)
	if err != nil {
		return nil, err
	}
	stream.lows, stream.highs = lows, highs
	return outputs, nil
}

// next returns the outputs of the next candle, whose RSI step, Peek or Update,
// calculates, and the sides after it.
func (stream *divergenceStream) next(inputs indicator.Values, step func(indicator.Stream, indicator.Values) (indicator.Values, error)) (outputs indicator.Values, lows, highs sideStream, err error) {
	values, err := indicator.ReadValues(inputs, stream.fields)
	if err != nil {
		return nil, sideStream{}, sideStream{}, fmt.Errorf("%w: %w", indicator.ErrInvalidRequest, err)
	}
	calculated, err := step(stream.rsi, indicator.Values{"source": values[0]})
	if err != nil {
		return nil, sideStream{}, sideStream{}, err
	}
	rsi := calculated["rsi"]
	outputs = indicator.Values{"rsi": rsi}
	outputs["bull"], outputs["bull_bars"], lows = stream.lows.next(rsi, values[2])
	outputs["bear"], outputs["bear_bars"], highs = stream.highs.next(rsi, values[1])
	return outputs, lows, highs, nil
}

// side finds the divergences of one side, those of the pivot lows or of the
// pivot highs, which pivot tells.
type side struct {
	// rsi are the RSI values and prices the lows or highs at them.
	rsi, prices []float64
	// inPrices finds the pivots in the prices rather than in the RSI.
	inPrices    bool
	left, right int
	pivot       func(values []float64, at, left, right int) bool
	// diverges tells a divergence from the RSI and the prices at a pivot and
	// at the one before it.
	diverges func(rsi, rsiBefore, price, priceBefore float64) bool
}

// swing is a pivot: its position among the RSI values, and the RSI and the
// price there. The zero swing is no pivot: the first one lies behind the
// candles it stands out from.
type swing struct {
	at         int
	rsi, price float64
}

// divergences holds, on the candle confirming each pivot, the RSI at the
// pivot when it diverges from the pivot before, and in bars the candles from
// that pivot before to it; nothing elsewhere. The first RSI value lies on the
// candle offset. last is the latest pivot, zero without one. The rule's
// pivot > 0 needs no check: prices are positive, and the RSI is never
// negative, so a higher RSI low is positive, and so is an RSI high above the
// RSI of the candles after it.
func (side side) divergences(offset int) (result, bars indicator.Series, last swing) {
	result = indicator.Series{Offset: offset + side.left + side.right, Values: []float64{}}
	for range max(0, len(side.rsi)-side.left-side.right) {
		result.Values = append(result.Values, math.NaN())
	}
	bars = indicator.Series{Offset: result.Offset, Values: slices.Clone(result.Values)}
	in := side.rsi
	if side.inPrices {
		in = side.prices
	}
	for _, at := range confirmed(in, side.left, side.right, side.pivot) {
		found := swing{at: at, rsi: side.rsi[at], price: side.prices[at]}
		result.Values[at-side.left], bars.Values[at-side.left] = side.compare(last, found)
		last = found
	}
	return result, bars, last
}

// stream continues the side after its last pivot, zero without one.
func (side side) stream(last swing) sideStream {
	stream := sideStream{side: side, last: last, count: len(side.rsi)}
	stream.rsi, stream.prices = ending(side.rsi, side.left+side.right), ending(side.prices, side.left+side.right)
	return stream
}

// sideStream continues the divergences of a side, whose rsi and prices are
// only the last ones the next candle can confirm a pivot among.
type sideStream struct {
	side
	// last is the latest pivot, zero without one.
	last swing
	// count is the number of RSI values so far.
	count int
}

// next returns the values of divergences on the next candle, whose RSI, empty
// while the RSI warms up, and price are given, and the stream after it.
func (stream sideStream) next(rsi, price float64) (result, bars float64, after sideStream) {
	if indicator.Empty(rsi) {
		return math.NaN(), math.NaN(), stream
	}
	after = stream
	rsis, prices := followedBy(stream.rsi, rsi), followedBy(stream.prices, price)
	after.rsi, after.prices = ending(rsis, stream.left+stream.right), ending(prices, stream.left+stream.right)
	after.count++
	in := rsis
	if stream.inPrices {
		in = prices
	}
	if indicator.Empty(confirmation(in, stream.left, stream.right, stream.pivot)) {
		return math.NaN(), math.NaN(), after
	}
	after.last = swing{at: stream.count - stream.right, rsi: rsis[stream.left], price: prices[stream.left]}
	result, bars = stream.compare(stream.last, after.last)
	return result, bars, after
}

// compare returns the RSI at the pivot found when it diverges from the pivot
// before, and the candles between them; both are empty otherwise.
func (side side) compare(before, found swing) (result, bars float64) {
	if before == (swing{}) {
		return math.NaN(), math.NaN()
	}
	// The candles between the pivots are those between their confirmations,
	// which Prev(BarsSince(…), 1) counts on the later one as TradingView's
	// ta.barssince(plFound[1]) does.
	between := found.at - before.at - 1
	if between < minBetween || between > maxBetween || !side.diverges(found.rsi, before.rsi, found.price, before.price) {
		return math.NaN(), math.NaN()
	}
	return found.rsi, float64(found.at - before.at)
}

// bullish is a higher RSI low beside a lower price low; bearish a lower RSI
// high beside a higher price high.
func bullish(rsi, rsiBefore, low, lowBefore float64) bool {
	return rsi > rsiBefore && low < lowBefore
}

func bearish(rsi, rsiBefore, high, highBefore float64) bool {
	return rsi < rsiBefore && high > highBefore
}

func rsiParameters() indicator.Parameters { return indicator.Parameters{"period": rsiPeriod} }
