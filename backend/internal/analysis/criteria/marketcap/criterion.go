// Package marketcap implements the minimum market capitalization criterion.
package marketcap

import (
	"context"
	"fmt"

	"crypto-scanner/internal/analysis"
	"crypto-scanner/internal/platform/numeric"
)

// Name identifies the criterion, USDMetric its market capitalization, and
// MissingCode the analysis.UnresolvedError of an instrument without one.
const (
	Name        = "market_cap"
	USDMetric   = analysis.MarketCapUSD
	MissingCode = "market_cap_missing"
)

// New returns a criterion that matches from minimumUSD on. It reads the
// market-cap fact selected from PostgreSQL; refreshing that fact belongs to
// the marketcap synchronizer. It fails with analysis.ErrInvalidArgument for a
// minimum out of range.
func New(minimumUSD float64) (analysis.Criterion, error) {
	if !numeric.Finite(minimumUSD) || minimumUSD < 0 {
		return nil, fmt.Errorf("%s parameters: %w", Name, analysis.ErrInvalidArgument)
	}
	return criterion{minimumUSD: minimumUSD}, nil
}

type criterion struct{ minimumUSD float64 }

func (criterion) Name() string                               { return Name }
func (criterion) Requirements() []analysis.CandleRequirement { return nil }

func (c criterion) Constrain(selection *analysis.Selection) {
	selection.ConstrainAtLeast(analysis.SelectionFactMarketCapUSD, c.minimumUSD)
}
func (c criterion) Evaluate(_ context.Context, input analysis.Input) (analysis.Evaluation, error) {
	if input.Instrument.MarketCapUSD == nil {
		return analysis.Evaluation{}, &analysis.UnresolvedError{Code: MissingCode, Message: "Market capitalization could not be resolved"}
	}
	cap := *input.Instrument.MarketCapUSD
	return analysis.Evaluation{Matched: cap >= c.minimumUSD, Metrics: map[string]float64{USDMetric: cap}}, nil
}
