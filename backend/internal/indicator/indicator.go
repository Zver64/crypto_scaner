// Package indicator defines the transport-independent contract for calculating
// technical indicators.
//
// Implementations consume and produce named numeric series and know nothing
// about candles, timestamps, persistence, HTTP, or a particular indicator
// library. Registry.CalculateRange and Registry.OpenRange are the candle-aware
// layer on top of that contract: they convert market.Candle history into input
// series and align the results with its candles. Concrete implementations live in adapter
// packages and are selected by a Registry.
package indicator

import "math"

// Type is the stable identifier of an indicator implementation.
type Type string

// Parameters contains implementation-specific indicator settings.
// Implementations own the validation and interpretation of their parameters.
type Parameters map[string]any

// Inputs contains numeric input series keyed by their implementation-defined
// names, for example "close". The core does not require all series to have the
// same length; that is part of each implementation's contract. Inputs are
// shared with the caller: implementations read them and never modify them.
type Inputs map[string][]float64

// Request describes one indicator calculation.
type Request struct {
	Type       Type
	Parameters Parameters
	Inputs     Inputs
}

// Series is one output series. Offset is the zero-based input position matching
// Values[0]. Values contains only valid values; warm-up placeholders must not be
// included. A sparse output (OutputDescriptor.Sparse) holds NaN where it is
// empty.
type Series struct {
	Offset int
	Values []float64
}

// Empty reports an empty value of a sparse output: calculated, with nothing
// there, unlike an unknown value, which could not be calculated. Empty values
// are never drawn, shown, or written to JSON.
func Empty(value float64) bool { return math.IsNaN(value) }

// Outputs contains indicator output series keyed by their
// implementation-defined names, for example "rsi".
type Outputs map[string]Series

// Result is the unified result returned by every indicator implementation.
type Result struct {
	Outputs Outputs
}

// Values are numbers of one candle by name: the inputs of a calculation, keyed
// like Inputs, or its outputs, keyed like Outputs, where an output without a
// value there, such as before the warm-up ends, is Empty.
type Values map[string]float64

// Stream continues a calculated history candle by candle. It belongs to one
// goroutine. A failed Update leaves it unusable.
type Stream interface {
	// Peek calculates the outputs of the candle that follows the history from
	// the inputs of that candle. It leaves the history as it was, so it is
	// called again whenever the forming candle changes.
	Peek(inputs Values) (Values, error)
	// Update is Peek that also adds the candle to the history.
	Update(inputs Values) (Values, error)
}

// ParameterKind is the value domain of one parameter.
type ParameterKind string

const (
	ParameterInteger ParameterKind = "integer"
	ParameterReal    ParameterKind = "real"
	// ParameterChoice is an integer limited to the listed Choices.
	ParameterChoice ParameterKind = "choice"
	// ParameterSource chooses the series of the input named by its key: one
	// of the listed Choices, which name candle fields (FieldChoices) unless
	// the module reads a choice itself, or the output of another indicator
	// (Source). The Registry validates and normalizes its value and supplies
	// the series; implementations leave it out of Normalize and Lookback.
	ParameterSource ParameterKind = "source"
)

// Choice is one allowed value of a ParameterChoice parameter. Name is the
// stable identifier of a named value, such as the candle field "volume", and
// is empty for plain enumerations.
type Choice struct {
	Value int
	Title string
	Name  string
}

// ParameterDescriptor describes one parameter accepted by Normalize.
type ParameterDescriptor struct {
	Key         string
	Title       string
	Description string
	Kind        ParameterKind
	Default     float64
	// Minimum and Maximum bound integer and real parameters.
	Minimum float64
	Maximum float64
	Choices []Choice
}

// OutputStyle suggests how clients draw an output series.
type OutputStyle string

const (
	OutputLine       OutputStyle = "line"
	OutputDashedLine OutputStyle = "dashed_line"
	OutputHistogram  OutputStyle = "histogram"
	OutputUpperLimit OutputStyle = "upper_limit"
	OutputLowerLimit OutputStyle = "lower_limit"
	// OutputMarkerAbove and OutputMarkerBelow are points drawn above and
	// below the candles holding a value.
	OutputMarkerAbove OutputStyle = "marker_above"
	OutputMarkerBelow OutputStyle = "marker_below"
	// OutputValue is read, such as by rules and tables, but never drawn.
	OutputValue OutputStyle = "value"
)

// OutputDescriptor describes one output series returned by Calculate.
type OutputDescriptor struct {
	Name  string
	Style OutputStyle
	// Sparse marks an output with a value only on some candles and empty on
	// the others.
	Sparse bool
}

// Descriptor is the self-description of an implementation. Registries use it
// to dispatch and validate results, and clients use it to build settings.
type Descriptor struct {
	Type  Type
	Title string
	Group string
	// Overlay reports outputs on the price scale.
	Overlay bool
	// Pattern reports a candlestick pattern: an output is non-zero on candles
	// where the pattern is found, positive when bullish and negative when
	// bearish.
	Pattern bool
	// Unstable reports that values depend on all preceding history, not only
	// on Lookback, so comparable values need the same history depth.
	Unstable bool
	// Internal reports a module the backend uses itself; clients cannot
	// configure it.
	Internal bool
	// Inputs names the input slots consumed by Calculate: candle fields, or
	// the key of the source parameter that chooses the series.
	Inputs     []string
	Parameters []ParameterDescriptor
	// Outputs names the series returned by Calculate, for example "rsi".
	Outputs []OutputDescriptor
}

// Implementation is the contract implemented by a concrete indicator adapter.
// Parameter and input validation specific to an indicator belongs in the
// implementation, while Registry validates the common result contract.
type Implementation interface {
	Describe() Descriptor
	// Normalize validates parameters and returns their canonical form with
	// defaults filled in, so equal settings compare equal. Source parameters
	// are accepted and left out: the Registry adds their canonical values.
	Normalize(parameters Parameters) (Parameters, error)
	// Fields returns the names of the series Calculate reads, in input order
	// and keyed by those names in Inputs: each a candle field or the key of a
	// source parameter, whose series the Registry supplies.
	Fields(parameters Parameters) ([]string, error)
	// Lookback does not count the lookback of a nested source, which the
	// Registry adds.
	Lookback(parameters Parameters) (int, error)
	Calculate(parameters Parameters, inputs Inputs) (Result, error)
	// Open is Calculate that also returns the stream continuing the inputs,
	// whose outputs equal those of Calculate over the inputs and the candles
	// after them.
	Open(parameters Parameters, inputs Inputs) (Result, Stream, error)
}
