// Package drawings contains the use cases of the shapes a user draws on the
// chart of an instrument.
package drawings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/numeric"

	"github.com/google/uuid"
)

// MaxPerInstrument bounds the drawings of one user on one instrument.
const MaxPerInstrument = 200

var (
	ErrLimit = errors.New("drawing limit reached")
	// ErrIDTaken rejects the id of a drawing of the same user on another
	// instrument.
	ErrIDTaken = errors.New("drawing id belongs to another instrument")
)

// InvalidError says why a drawing is invalid.
type InvalidError struct{ Reason string }

func (err *InvalidError) Error() string { return "invalid drawing: " + err.Reason }

func invalid(format string, args ...any) error {
	return &InvalidError{Reason: fmt.Sprintf(format, args...)}
}

type Kind string

const (
	HorizontalLine  Kind = "horizontal_line"
	Segment         Kind = "segment"
	Ray             Kind = "ray"
	TrianglePattern Kind = "triangle_pattern"
	FibRetracement  Kind = "fib_retracement"
)

// pointCounts is the number of points that define a drawing of each kind.
var pointCounts = map[Kind]int{HorizontalLine: 1, Segment: 2, Ray: 2, TrianglePattern: 4, FibRetracement: 2}

type Color string

const (
	Yellow Color = "yellow"
	Blue   Color = "blue"
	Green  Color = "green"
	Red    Color = "red"
	Orange Color = "orange"
	Violet Color = "violet"
	Gray   Color = "gray"
)

var colors = []Color{Yellow, Blue, Green, Red, Orange, Violet, Gray}

const (
	minWidth = 1
	maxWidth = 4
)

// Points are drawn beyond the candles on both sides, so their times are
// bounded only to what a chart can reach: from minTime, before maxTime.
var (
	minTime = time.Unix(0, 0)
	maxTime = time.Date(2200, time.January, 1, 0, 0, 0, 0, time.UTC)
)

// Point is a place on the chart; its time need not be the time of a candle.
type Point struct {
	Time  time.Time
	Price float64
}

type Drawing struct {
	ID     uuid.UUID
	Kind   Kind
	Points []Point
	Color  Color
	Width  int
	// Intervals are the timeframes on whose charts the drawing is visible.
	Intervals []market.CandleInterval
	// Extended is whether a FibRetracement continues to the right edge of the
	// chart. The other kinds ignore it.
	Extended bool
}

func (drawing Drawing) validate() error {
	count, ok := pointCounts[drawing.Kind]
	if !ok {
		return invalid("unknown kind %q", drawing.Kind)
	}
	if len(drawing.Points) != count {
		return invalid("%s must have %d point(s), not %d", drawing.Kind, count, len(drawing.Points))
	}
	for _, point := range drawing.Points {
		if !numeric.Finite(point.Price) {
			return invalid("price must be a finite number")
		}
		if point.Time.Before(minTime) || !point.Time.Before(maxTime) {
			return invalid("time must be from %d through %d", minTime.UTC().Year(), maxTime.Year()-1)
		}
	}
	if !slices.Contains(colors, drawing.Color) {
		return invalid("unknown color %q", drawing.Color)
	}
	if drawing.Width < minWidth || drawing.Width > maxWidth {
		return invalid("width must be from %d to %d", minWidth, maxWidth)
	}
	return validateIntervals(drawing.Intervals)
}

func validateIntervals(intervals []market.CandleInterval) error {
	if len(intervals) == 0 {
		return invalid("intervals must not be empty")
	}
	for i, interval := range intervals {
		if !interval.Valid() {
			return invalid("unknown interval %q", interval)
		}
		if slices.Contains(intervals[:i], interval) {
			return invalid("interval %q is repeated", interval)
		}
	}
	return nil
}

// sortedIntervals returns the intervals in increasing granularity.
func sortedIntervals(intervals []market.CandleInterval) []market.CandleInterval {
	return slices.DeleteFunc(market.CandleIntervals(), func(interval market.CandleInterval) bool {
		return !slices.Contains(intervals, interval)
	})
}

type Store interface {
	// ListDrawings returns the drawings in creation order.
	ListDrawings(ctx context.Context, userID int64, symbol string) ([]Drawing, error)
	// SaveDrawing creates the drawing or replaces the user's drawing with its
	// id. It fails with ErrIDTaken when that one is on another instrument, and
	// with ErrLimit when a new one would exceed MaxPerInstrument.
	SaveDrawing(ctx context.Context, userID int64, symbol string, drawing Drawing) error
	// DeleteDrawing succeeds also when there is no such drawing.
	DeleteDrawing(ctx context.Context, userID int64, symbol string, id uuid.UUID) error
}

type Service struct{ store Store }

func New(store Store) (*Service, error) {
	if store == nil {
		return nil, errors.New("drawings store is required")
	}
	return &Service{store: store}, nil
}

func (s *Service) List(ctx context.Context, userID int64, symbol string) ([]Drawing, error) {
	return s.store.ListDrawings(ctx, userID, market.NormalizeSymbol(symbol))
}

// Save creates the drawing or replaces it whole, and returns it as stored: with
// its intervals in increasing granularity. It fails with an *InvalidError when
// the drawing is invalid.
func (s *Service) Save(ctx context.Context, userID int64, symbol string, drawing Drawing) (Drawing, error) {
	if err := drawing.validate(); err != nil {
		return Drawing{}, err
	}
	drawing.Intervals = sortedIntervals(drawing.Intervals)
	if err := s.store.SaveDrawing(ctx, userID, market.NormalizeSymbol(symbol), drawing); err != nil {
		return Drawing{}, err
	}
	return drawing, nil
}

func (s *Service) Delete(ctx context.Context, userID int64, symbol string, id uuid.UUID) error {
	return s.store.DeleteDrawing(ctx, userID, market.NormalizeSymbol(symbol), id)
}
