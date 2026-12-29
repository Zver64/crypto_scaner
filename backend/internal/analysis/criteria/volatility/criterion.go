// Package volatility implements the volatility criterion using candle-range percentiles.
package volatility

import (
	"context"
	"fmt"

	"crypto-scanner/internal/analysis"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/numeric"
)

// Name identifies the criterion, and RangePercentMetric its evaluated range.
const (
	Name               = "volatility"
	RangePercentMetric = "range_percent"
)

// Parameters configure the criterion: over the latest Period candles of Unit,
// it evaluates the range that Percentile percent of them reach, and matches
// from MinimumRangePercent on.
type Parameters struct {
	Unit                analysis.Unit
	Period              int
	Percentile          float64
	MinimumRangePercent float64
}

// New fails with analysis.ErrInvalidArgument for parameters out of range.
func New(parameters Parameters) (analysis.Criterion, error) {
	if (parameters.Unit != analysis.UnitDays && parameters.Unit != analysis.UnitHours) ||
		parameters.Period < 1 || parameters.Period > market.SyncDepth ||
		!(parameters.Percentile >= 0 && parameters.Percentile <= 100) ||
		!numeric.Finite(parameters.MinimumRangePercent) || parameters.MinimumRangePercent < 0 {
		return nil, fmt.Errorf("%s parameters: %w", Name, analysis.ErrInvalidArgument)
	}
	return criterion(parameters), nil
}

type criterion Parameters

func (criterion) Name() string { return Name }
func (c criterion) Requirements() []analysis.CandleRequirement {
	return []analysis.CandleRequirement{{Unit: c.Unit, Count: c.Period}}
}

func (criterion) Constrain(*analysis.Selection) {}

func (c criterion) Evaluate(_ context.Context, input analysis.Input) (analysis.Evaluation, error) {
	candles := input.Candles[c.Unit]
	if len(candles) < c.Period {
		return analysis.Evaluation{}, &analysis.InsufficientHistoryError{Criterion: c.Name(), Unit: c.Unit, Required: c.Period, Available: len(candles)}
	}
	candles = candles[len(candles)-c.Period:]
	// A candle without a positive open has no range, so only the candles
	// after the latest such one are valid history.
	for i := len(candles) - 1; i >= 0; i-- {
		if !(candles[i].Open > 0) {
			return analysis.Evaluation{}, &analysis.InsufficientHistoryError{Criterion: c.Name(), Unit: c.Unit, Required: c.Period, Available: len(candles) - 1 - i}
		}
	}
	ranges := make([]float64, len(candles))
	for i, candle := range candles {
		ranges[i] = candle.RangePercent()
	}
	value := numeric.ExceedancePercentile(ranges, c.Percentile)
	return analysis.Evaluation{Name: c.Name(), Unit: c.Unit, Matched: value >= c.MinimumRangePercent, Metrics: map[string]float64{RangePercentMetric: value}, CandleCount: len(candles), From: candles[0].OpenTime.UTC(), To: candles[len(candles)-1].OpenTime.UTC()}, nil
}
