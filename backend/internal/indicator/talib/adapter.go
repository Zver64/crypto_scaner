package talib

import (
	"fmt"
	"math"
	"slices"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"

	ta "ta-lib.github.io/go"
)

const (
	// RSIType is the stable registry identifier for the relative strength index.
	RSIType indicator.Type = "rsi"
	// EMAType is the stable registry identifier for the exponential moving average.
	EMAType indicator.Type = "ema"
	// SupertrendType is the stable registry identifier for the SUPERTREND.
	SupertrendType indicator.Type = "supertrend"
)

// core holds the default settings of TA-Lib, which nothing changes, so
// calculations share it.
var core = ta.NewCore()

// maTypes are the TA-Lib moving average types by their TA_MAType values,
// which calls write by name. TA_MAType_DISABLED (10) and TA_MAType_DEFAULT
// (11) are not moving averages.
var maTypes = []indicator.Choice{
	{Value: 0, Title: "SMA", Name: "sma"}, {Value: 1, Title: "EMA", Name: "ema"}, {Value: 2, Title: "WMA", Name: "wma"},
	{Value: 3, Title: "DEMA", Name: "dema"}, {Value: 4, Title: "TEMA", Name: "tema"}, {Value: 5, Title: "TRIMA", Name: "trima"},
	{Value: 6, Title: "KAMA", Name: "kama"}, {Value: 7, Title: "MAMA", Name: "mama"}, {Value: 8, Title: "T3", Name: "t3"},
	{Value: 9, Title: "HMA", Name: "hma"}, {Value: 12, Title: "ZLEMA", Name: "zlema"}, {Value: 13, Title: "RMA", Name: "rma"},
	{Value: 14, Title: "VIDYA", Name: "vidya"}, {Value: 15, Title: "ALMA", Name: "alma"},
}

// sourceClose is the default source: the close price.
var sourceClose = float64(slices.Index(indicator.CandleFields, "close"))

type paramKind int

const (
	paramInteger paramKind = iota
	paramReal
	paramMAType
	// paramSource chooses the series of the input named by its key
	// (indicator.ParameterSource).
	paramSource
)

type param struct {
	key          string
	title        string
	description  string
	kind         paramKind
	minimum      float64
	maximum      float64
	defaultValue float64
}

type output struct {
	name  string
	style indicator.OutputStyle
	// sparse outputs are empty where TA-Lib returns NaN or an infinity.
	sparse bool
}

// step calculates the outputs of the candle that follows a history from its
// inputs. Inputs and outputs are in the order of the spec.
type step func(in, out []float64) error

// steps are the calculations of an open TA-Lib stream: peek leaves the
// history as it was, and update adds the candle to it.
type steps struct{ peek, update step }

// spec is one generated TA-Lib function. Option values reach lookback, call,
// and open in params order, followed by the source parameters they ignore;
// call receives inputs in inputs order and writes outputs in outputs order,
// each from the first input past the lookback on. open does the same and
// returns the stream continuing the inputs. An input named after a source
// parameter reads the series that parameter chooses, which the registry
// supplies.
type spec struct {
	name          string
	indicatorType indicator.Type
	title         string
	group         string
	overlap       bool
	candlestick   bool
	unstable      bool
	inputs        []string
	params        []param
	outputs       []output
	lookback      func(p []float64) (int, error)
	call          func(in [][]float64, p []float64, out [][]float64) (ta.OutRange, error)
	open          func(in [][]float64, p []float64, out [][]float64) (steps, ta.OutRange, error)
}

// New returns one implementation per generated TA-Lib function.
func New() []indicator.Implementation {
	result := make([]indicator.Implementation, len(functions))
	for index := range functions {
		result[index] = &function{spec: &functions[index]}
	}
	return result
}

// function adapts any generated spec to the indicator contract.
type function struct {
	spec *spec
}

func (f *function) Describe() indicator.Descriptor {
	descriptor := indicator.Descriptor{
		Type:     f.spec.indicatorType,
		Title:    f.spec.title,
		Group:    f.spec.group,
		Overlay:  f.spec.overlap,
		Pattern:  f.spec.candlestick,
		Unstable: f.spec.unstable,
		Inputs:   slices.Clone(f.spec.inputs),
	}
	for _, p := range f.spec.params {
		parameter := indicator.ParameterDescriptor{
			Key: p.key, Title: p.title, Description: p.description, Default: p.defaultValue,
		}
		switch p.kind {
		case paramInteger:
			parameter.Kind = indicator.ParameterInteger
			parameter.Minimum, parameter.Maximum = p.minimum, integerMaximum(p)
		case paramReal:
			parameter.Kind = indicator.ParameterReal
			parameter.Minimum, parameter.Maximum = p.minimum, p.maximum
		case paramMAType:
			parameter.Kind = indicator.ParameterChoice
			parameter.Choices = slices.Clone(maTypes)
		case paramSource:
			parameter.Kind = indicator.ParameterSource
			parameter.Choices = indicator.FieldChoices()
		}
		descriptor.Parameters = append(descriptor.Parameters, parameter)
	}
	for _, o := range f.spec.outputs {
		descriptor.Outputs = append(descriptor.Outputs, indicator.OutputDescriptor{Name: o.name, Style: o.style, Sparse: o.sparse})
	}
	return descriptor
}

func (f *function) Normalize(parameters indicator.Parameters) (indicator.Parameters, error) {
	values, err := f.values(parameters)
	if err != nil {
		return nil, err
	}
	result := make(indicator.Parameters, len(values))
	for index, p := range f.spec.params {
		switch p.kind {
		case paramSource:
		case paramReal:
			result[p.key] = values[index]
		default:
			result[p.key] = int(values[index])
		}
	}
	return result, nil
}

func (f *function) Fields(parameters indicator.Parameters) ([]string, error) {
	if _, err := f.values(parameters); err != nil {
		return nil, err
	}
	return slices.Clone(f.spec.inputs), nil
}

func (f *function) Lookback(parameters indicator.Parameters) (int, error) {
	values, err := f.values(parameters)
	if err != nil {
		return 0, err
	}
	return f.lookback(values)
}

func (f *function) lookback(values []float64) (int, error) {
	lookback, err := f.spec.lookback(values)
	if err != nil {
		return 0, fmt.Errorf("%w: %s rejected parameters %v: %w", indicator.ErrInvalidRequest, f.spec.name, values, err)
	}
	return lookback, nil
}

func (f *function) Calculate(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, error) {
	options, series, offset, err := f.read(parameters, inputs)
	if err != nil {
		return indicator.Result{}, err
	}
	calculated := f.allocate(len(series[0]) - offset)
	if len(series[0]) > offset {
		written, err := f.spec.call(series, options, calculated)
		if err := f.check(written, offset, len(calculated[0]), err); err != nil {
			return indicator.Result{}, err
		}
	}
	return f.result(offset, calculated), nil
}

func (f *function) Open(parameters indicator.Parameters, inputs indicator.Inputs) (indicator.Result, indicator.Stream, error) {
	options, series, offset, err := f.read(parameters, inputs)
	if err != nil {
		return indicator.Result{}, nil, err
	}
	if len(series[0]) <= offset {
		warming := &warming{function: f, options: options, series: series, offset: offset}
		return f.result(offset, f.allocate(0)), &stream{function: f, steps: steps{peek: warming.peek, update: warming.update}}, nil
	}
	calculated := f.allocate(len(series[0]) - offset)
	steps, err := f.open(options, series, offset, calculated)
	if err != nil {
		return indicator.Result{}, nil, err
	}
	return f.result(offset, calculated), &stream{function: f, steps: steps}, nil
}

// open opens a TA-Lib stream on series, which are longer than offset, and
// writes their outputs to calculated.
func (f *function) open(options []float64, series [][]float64, offset int, calculated [][]float64) (steps, error) {
	opened, written, err := f.spec.open(series, options, calculated)
	return opened, f.check(written, offset, len(calculated[0]), err)
}

// read validates parameters and inputs and returns the option values and the
// input series in spec order, and the lookback.
func (f *function) read(parameters indicator.Parameters, inputs indicator.Inputs) (options []float64, series [][]float64, offset int, err error) {
	if options, err = f.values(parameters); err != nil {
		return nil, nil, 0, err
	}
	if series, err = indicator.ReadInputs(inputs, f.spec.inputs); err != nil {
		return nil, nil, 0, fmt.Errorf("%w: %w", indicator.ErrInvalidRequest, err)
	}
	offset, err = f.lookback(options)
	return options, series, offset, err
}

// warming continues a history of at most offset candles, which TA-Lib opens no
// stream on: the first value comes on the candle after offset others, and
// until then there is none.
type warming struct {
	*function
	options []float64
	series  [][]float64
	offset  int
	// opened is the TA-Lib stream, opened by the candle of the first value.
	opened *steps
}

func (warming *warming) peek(in, out []float64) error {
	if warming.opened != nil {
		return warming.opened.peek(in, out)
	}
	if len(warming.series[0]) < warming.offset {
		return empty(out)
	}
	_, err := warming.open(warming.options, warming.with(in), warming.offset, single(out))
	return err
}

func (warming *warming) update(in, out []float64) error {
	if warming.opened != nil {
		return warming.opened.update(in, out)
	}
	warming.series = warming.with(in)
	if len(warming.series[0]) <= warming.offset {
		return empty(out)
	}
	opened, err := warming.open(warming.options, warming.series, warming.offset, single(out))
	warming.opened, warming.series = &opened, nil
	return err
}

// with returns the series followed by in in new lists.
func (warming *warming) with(in []float64) [][]float64 {
	extended := make([][]float64, len(warming.series))
	for index, values := range warming.series {
		extended[index] = append(slices.Clip(values), in[index])
	}
	return extended
}

// single returns the series of one value that write to out.
func single(out []float64) [][]float64 {
	series := make([][]float64, len(out))
	for index := range out {
		series[index] = out[index : index+1 : index+1]
	}
	return series
}

// empty leaves the outputs without values.
func empty(out []float64) error {
	for index := range out {
		out[index] = math.NaN()
	}
	return nil
}

// stream names the inputs and outputs of steps.
type stream struct {
	*function
	steps steps
}

func (stream *stream) Peek(inputs indicator.Values) (indicator.Values, error) {
	return stream.next(inputs, stream.steps.peek)
}

func (stream *stream) Update(inputs indicator.Values) (indicator.Values, error) {
	return stream.next(inputs, stream.steps.update)
}

func (stream *stream) next(inputs indicator.Values, step step) (indicator.Values, error) {
	spec := stream.spec
	in, err := indicator.ReadValues(inputs, spec.inputs)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", indicator.ErrInvalidRequest, err)
	}
	out := make([]float64, len(spec.outputs))
	if err := step(in, out); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", indicator.ErrInvalidRequest, spec.name, err)
	}
	outputs := make(indicator.Values, len(out))
	for index, output := range spec.outputs {
		if output.sparse {
			clearInfinities(out[index : index+1])
		}
		outputs[output.name] = out[index]
	}
	return outputs, nil
}

// allocate returns a series of count values for each output, empty when count
// is negative.
func (f *function) allocate(count int) [][]float64 {
	outputs := make([][]float64, len(f.spec.outputs))
	for index := range outputs {
		outputs[index] = make([]float64, max(0, count))
	}
	return outputs
}

// check reports a failed calculation, or one that did not write count values
// from offset on.
func (f *function) check(written ta.OutRange, offset, count int, err error) error {
	if err != nil {
		return fmt.Errorf("%w: %s: %w", indicator.ErrInvalidRequest, f.spec.name, err)
	}
	if written.BegIdx != offset || written.NBElement != count {
		return fmt.Errorf("%w: %s returned %d values from %d, want %d from %d", indicator.ErrInvalidResult, f.spec.name, written.NBElement, written.BegIdx, count, offset)
	}
	return nil
}

// result names the calculated outputs, which start at offset.
func (f *function) result(offset int, calculated [][]float64) indicator.Result {
	outputs := make(indicator.Outputs, len(calculated))
	for index, output := range f.spec.outputs {
		if output.sparse {
			clearInfinities(calculated[index])
		}
		outputs[output.name] = indicator.Series{Offset: offset, Values: calculated[index]}
	}
	return indicator.Result{Outputs: outputs}
}

// clearInfinities empties the infinite values of a sparse output.
func clearInfinities(values []float64) {
	for index, value := range values {
		if math.IsInf(value, 0) {
			values[index] = math.NaN()
		}
	}
}

// values validates parameters and returns them in spec order with defaults for
// omitted keys. Source parameters, which the registry validates, stay zero.
func (f *function) values(parameters indicator.Parameters) ([]float64, error) {
	for key := range parameters {
		if !slices.ContainsFunc(f.spec.params, func(p param) bool { return p.key == key }) {
			return nil, fmt.Errorf("%w: %s has no parameter %q", indicator.ErrInvalidRequest, f.spec.indicatorType, key)
		}
	}
	values := make([]float64, len(f.spec.params))
	for index, p := range f.spec.params {
		raw, exists := parameters[p.key]
		if p.kind == paramSource {
			continue
		}
		if !exists {
			values[index] = p.defaultValue
			continue
		}
		value, err := indicator.ParseNumber(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %s %w", indicator.ErrInvalidRequest, p.key, err)
		}
		switch p.kind {
		case paramInteger:
			if math.Trunc(value) != value || value < p.minimum || value > integerMaximum(p) {
				return nil, fmt.Errorf("%w: %s must be an integer between %g and %g", indicator.ErrInvalidRequest, p.key, p.minimum, integerMaximum(p))
			}
		case paramReal:
			if value < p.minimum || value > p.maximum {
				return nil, fmt.Errorf("%w: %s must be between %g and %g", indicator.ErrInvalidRequest, p.key, p.minimum, p.maximum)
			}
		case paramMAType:
			if !slices.ContainsFunc(maTypes, func(choice indicator.Choice) bool { return float64(choice.Value) == value }) {
				return nil, fmt.Errorf("%w: %s must be a moving average type", indicator.ErrInvalidRequest, p.key)
			}
		}
		values[index] = value
	}
	return values, nil
}

// integerMaximum caps TA-Lib's period limits (up to 100000) at the stored
// history depth, which no calculation can exceed.
func integerMaximum(p param) float64 { return min(p.maximum, market.SyncDepth) }

// floats copies the integer output values to out.
func floats(out []float64, values []int32) {
	for index, value := range values {
		out[index] = float64(value)
	}
}
