// Package chart coordinates candle pages with the shared indicator registry.
package chart

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
)

var ErrInvalidRequest = errors.New("invalid chart request")

const (
	// DefaultRange is the initial chart range; larger ranges come from scroll-back.
	DefaultRange = 200
	// MaxRange bounds the number of closed candles in one chart to the
	// history synchronization keeps complete.
	MaxRange = market.SyncDepth
	// MaxIndicators bounds the indicator selection of one chart.
	MaxIndicators        = 8
	maxIndicatorLookback = 5000
)

type Store interface {
	GetActiveInstrumentBySymbol(context.Context, string) (market.Instrument, error)
	ListCandlePage(context.Context, int64, market.CandleInterval, *time.Time, int) (market.CandlePage, error)
}
type Request struct {
	Symbol     string
	Interval   market.CandleInterval
	Limit      int
	Indicators []indicator.Selection
}
type Page struct {
	Symbol  string
	Candles []market.Candle
	// Shapes draw the indicators over the candles, and Panes are the panes
	// below the candles they lie in.
	Shapes     []Shape
	Panes      []Pane
	HasMore    bool
	NextBefore *time.Time
}
type Service struct {
	store      Store
	indicators *indicator.Registry
	drawers    *Drawers
	catalog    CatalogSource
	logger     *slog.Logger
}

func NewService(store Store, indicators *indicator.Registry, drawers *Drawers, catalog CatalogSource, logger *slog.Logger) (*Service, error) {
	if store == nil || indicators == nil || drawers == nil || catalog == nil || logger == nil {
		return nil, errors.New("chart store, indicator registry, drawers, catalog, and logger are required")
	}
	return &Service{store: store, indicators: indicators, drawers: drawers, catalog: catalog, logger: logger.With("module", "chart")}, nil
}

// Catalog is what the charts of an interval draw: the indicators clients
// should request, and the panes a chart that requests exactly them has.
type Catalog struct {
	Indicators []CatalogIndicator
	Panes      []Pane
}

// Catalog returns the catalog of interval charts. Drawers draw the same
// shapes whatever the values, so drawing the indicators over no candles lays
// out the panes of every frame of such a chart.
func (service *Service) Catalog(interval market.CandleInterval) (Catalog, error) {
	items := service.catalog.ChartCatalog(interval)
	indicators := make([]Calculated, len(items))
	for i, item := range items {
		indicators[i] = Calculated{ID: indicatorID(i), Calculation: indicator.Calculation{Type: item.Selection.Type, Parameters: item.Selection.Parameters}, Scale: item.Scale}
	}
	drawing, err := service.drawers.Draw(nil, indicators)
	if err != nil {
		return Catalog{}, fmt.Errorf("lay out the %s chart catalog: %w", interval, err)
	}
	return Catalog{Indicators: items, Panes: drawing.Panes}, nil
}

// indicatorID names an indicator of a chart by its position in the request,
// the same as in the catalog.
func indicatorID(position int) string { return strconv.Itoa(position) }

// Build resolves the symbol and loads the chart range with indicator warm-up.
func (service *Service) Build(ctx context.Context, request Request) (Page, error) {
	loaded, err := service.load(ctx, nil, request)
	if err != nil {
		return Page{}, err
	}
	page, err := service.draw(&loaded, request.Interval, nil, request.Indicators)
	if err != nil {
		return Page{}, fmt.Errorf("%w: calculate: %w", ErrInvalidRequest, err)
	}
	return page, nil
}

// load reads the closed candles of the chart range and its indicator
// warm-up. A resolved instrument skips the symbol lookup.
func (service *Service) load(ctx context.Context, instrument *market.Instrument, request Request) (history, error) {
	symbol := market.NormalizeSymbol(request.Symbol)
	if service == nil || symbol == "" || !request.Interval.Valid() || request.Limit <= 0 {
		return history{}, fmt.Errorf("%w: symbol, interval, and limit are required", ErrInvalidRequest)
	}
	if request.Limit > MaxRange {
		return history{}, fmt.Errorf("%w: chart range exceeds limit", ErrInvalidRequest)
	}
	warmup, err := service.warmup(request.Indicators)
	if err != nil {
		return history{}, err
	}
	if instrument == nil {
		resolved, err := service.store.GetActiveInstrumentBySymbol(ctx, symbol)
		if err != nil {
			return history{}, fmt.Errorf("resolve chart instrument: %w", err)
		}
		instrument = &resolved
	}
	started := time.Now()
	stored, err := service.store.ListCandlePage(ctx, instrument.ID, request.Interval, nil, request.Limit+warmup)
	if err != nil {
		return history{}, fmt.Errorf("list chart candles: %w", err)
	}
	loadDuration := time.Since(started)
	split := max(0, len(stored.Candles)-request.Limit)
	service.logger.DebugContext(ctx, "chart range loaded", "symbol", instrument.Symbol, "interval", string(request.Interval), "limit", request.Limit, "warmup", warmup,
		"candles", len(stored.Candles), "load_duration", loadDuration)
	return history{instrument: *instrument, candles: stored.Candles, warmup: split, hasMore: stored.HasMore || split > 0}, nil
}

// Validate checks an indicator selection before any history is loaded.
func (service *Service) Validate(configs []indicator.Selection) error {
	if len(configs) > MaxIndicators {
		return fmt.Errorf("%w: indicator count must not exceed %d", ErrInvalidRequest, MaxIndicators)
	}
	for _, config := range configs {
		value, err := service.indicators.Lookback(config.Type, config.Parameters)
		if err != nil {
			return fmt.Errorf("%w: lookback for %q: %w", ErrInvalidRequest, config.Type, err)
		}
		if value > maxIndicatorLookback {
			return fmt.Errorf("%w: lookback for %q exceeds %d", ErrInvalidRequest, config.Type, maxIndicatorLookback)
		}
	}
	return nil
}

// warmup validates the selection and returns the number of closed candles
// loaded before the visible range: the largest Window but one.
func (service *Service) warmup(configs []indicator.Selection) (int, error) {
	if err := service.Validate(configs); err != nil {
		return 0, err
	}
	largest := 0
	for _, config := range configs {
		window, err := service.indicators.Window(config)
		if err != nil {
			return 0, err
		}
		largest = max(largest, window-1)
	}
	return largest, nil
}

// calculate runs each indicator over its own Window of warm-up before the
// range, the candles from index first, so its points do not depend on the
// other indicators, and keeps only the points of the range.
func (service *Service) calculate(interval market.CandleInterval, candles []market.Candle, first int, configs []indicator.Selection) ([]indicator.Calculation, error) {
	// The indicators share the history, which converts each candle field once
	// for all of them.
	prepared := indicator.NewHistory(interval, candles)
	results := make([]indicator.Calculation, len(configs))
	for index, config := range configs {
		window, err := service.indicators.Window(config)
		if err != nil {
			return nil, err
		}
		if results[index], err = service.indicators.CalculateCandles(prepared, max(0, first-(window-1)), first, config); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// draw calculates the indicators over the candles of closed, followed by the
// forming one unless it is nil, and draws them. A pane takes the scale of the
// catalog indicator with its selection; the indicators are named by their
// position. The candles of the page are those of closed, not copies.
func (service *Service) draw(closed *history, interval market.CandleInterval, forming *market.Candle, configs []indicator.Selection) (Page, error) {
	candles := closed.withForming(forming)
	calculations, err := service.calculate(interval, candles, closed.warmup, configs)
	if err != nil {
		return Page{}, err
	}
	catalog := service.catalog.ChartCatalog(interval)
	indicators := make([]Calculated, len(calculations))
	for i, calculation := range calculations {
		indicators[i] = Calculated{ID: indicatorID(i), Calculation: calculation}
		if selection, err := service.indicators.Normalize(configs[i]); err == nil {
			if index := slices.IndexFunc(catalog, func(item CatalogIndicator) bool { return sameSelection(item.Selection, selection) }); index >= 0 {
				indicators[i].Scale = catalog[index].Scale
			}
		}
	}
	shown := candles[closed.warmup:]
	drawing, err := service.drawers.Draw(shown, indicators)
	if err != nil {
		return Page{}, err
	}
	return Page{
		Symbol: closed.instrument.Symbol, Candles: shown, Shapes: drawing.Shapes, Panes: drawing.Panes, HasMore: closed.hasMore,
		NextBefore: market.CandlePage{Candles: shown, HasMore: closed.hasMore}.NextBefore(),
	}, nil
}
