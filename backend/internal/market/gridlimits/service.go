// Package gridlimits serves what Binance grid bots derive their price range
// limits and minimum investment from, for the spot market and the USD-M and
// COIN-M perpetual contracts of an instrument's base asset. Prices (the spot
// average price, futures mark prices) are cached per symbol for a few
// seconds; order filters and leverage brackets change rarely and are cached
// for a day after a client asks for them. Clients apply the bots' formulas.
package gridlimits

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/logging"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

const (
	// filtersTTL is how long fetched order filters and leverage brackets are
	// reused.
	filtersTTL = 24 * time.Hour
	// bracketsRetryDelay is how long a failed request of leverage brackets is
	// not repeated, so an unavailable endpoint does not hold up every answer.
	bracketsRetryDelay = 5 * time.Minute
	// priceTTL is how long a fetched average or mark price is reused, so
	// repeated requests do not spend the shared Binance request weight.
	priceTTL = 5 * time.Second
	// fetchTimeout bounds a shared exchange request.
	fetchTimeout = 10 * time.Second
)

// SpotFilters are the order filters of a spot symbol. A down multiplier is
// the lowest share of the average price a buy order may have, an up
// multiplier the highest share a sell order may have; each value is zero
// when the symbol has no such filter.
type SpotFilters struct {
	MinPrice          float64 // PRICE_FILTER
	MaxPrice          float64 // PRICE_FILTER
	TickSize          float64 // PRICE_FILTER
	BidMultiplierDown float64 // PERCENT_PRICE_BY_SIDE
	AskMultiplierUp   float64 // PERCENT_PRICE_BY_SIDE
	MultiplierDown    float64 // PERCENT_PRICE
	MultiplierUp      float64 // PERCENT_PRICE
	MinQty            float64 // LOT_SIZE
	StepSize          float64 // LOT_SIZE
	MinNotional       float64 // NOTIONAL, else MIN_NOTIONAL
}

// UsdmContract is a trading USD-M USDT perpetual contract and its order
// filters; a filter value is zero when the contract has no such filter.
type UsdmContract struct {
	Symbol      string
	TickSize    float64 // PRICE_FILTER
	MinQty      float64 // LOT_SIZE
	StepSize    float64 // LOT_SIZE
	MinNotional float64 // MIN_NOTIONAL
}

// CoinmContract is a trading COIN-M USD perpetual contract and its order
// filters; its quantities are in contracts of ContractSize USD each.
type CoinmContract struct {
	Symbol            string
	TickSize          float64 // PRICE_FILTER
	MinQty            float64 // LOT_SIZE
	StepSize          float64 // LOT_SIZE
	ContractSize      float64
	EqualQtyPrecision int
}

// LeverageBracket is the first, lowest notional leverage bracket of a futures
// contract.
type LeverageBracket struct {
	// MaintenanceMarginRate is a share of the position value, such as 0.004.
	MaintenanceMarginRate float64
	MaxLeverage           int
}

// SpotLimits are the current average price of a spot symbol and the order
// filters a spot grid bot derives its limits from. The multipliers are the
// stricter of the two percent price filters, zero when the symbol has
// neither.
type SpotLimits struct {
	AveragePrice      float64
	BidMultiplierDown float64
	AskMultiplierUp   float64
	MinPrice          float64
	MaxPrice          float64
	TickSize          float64
	MinQty            float64
	StepSize          float64
	MinNotional       float64
}

// UsdmLimits are the mark price, filters, and first leverage bracket of a
// USD-M perpetual contract; the bracket is nil when it is unavailable.
type UsdmLimits struct {
	MarkPrice float64
	Bracket   *LeverageBracket
	UsdmContract
}

// CoinmLimits are the mark price, filters, and first leverage bracket of a
// COIN-M perpetual contract; the bracket is nil when it is unavailable.
type CoinmLimits struct {
	MarkPrice float64
	Bracket   *LeverageBracket
	CoinmContract
}

// Limits are the grid limits of an instrument. A futures market is nil when
// the instrument's base asset has no trading USDT (USD-M) or USD (COIN-M)
// perpetual contract there or its data is unavailable.
type Limits struct {
	Symbol string
	Spot   SpotLimits
	Usdm   *UsdmLimits
	Coinm  *CoinmLimits
}

// Exchange reads the average price and order filters of a spot symbol.
type Exchange interface {
	AveragePrice(context.Context, string) (float64, error)
	SpotFilters(context.Context, string) (SpotFilters, error)
}

// Futures reads the trading perpetual contracts of a futures market, keyed
// by base asset, the first leverage brackets of its contracts, keyed by
// contract symbol, and the mark price of a contract symbol. The brackets are
// empty when the exchange cannot be asked for them.
type Futures[C any] interface {
	Contracts(context.Context) (map[string]C, error)
	LeverageBrackets(context.Context) (map[string]LeverageBracket, error)
	MarkPrice(context.Context, string) (float64, error)
}

// Instruments finds active instruments; an unknown or inactive symbol is
// market.ErrInstrumentNotFound.
type Instruments interface {
	GetActiveInstrumentBySymbol(context.Context, string) (market.Instrument, error)
}

type Options struct {
	Now func() time.Time
}

type cached[T any] struct {
	value     T
	fetchedAt time.Time
}

// cache keeps one value per key for ttl. Concurrent refreshes of a key share
// one request.
type cache[T any] struct {
	ttl time.Duration
	// retryDelay is how long a failed fetch of a key is not repeated and its
	// error is returned again; zero repeats it at once.
	retryDelay time.Duration
	group      singleflight.Group

	mu       sync.Mutex
	entries  map[string]cached[T]
	failures map[string]failedFetch
}

type failedFetch struct {
	err      error
	failedAt time.Time
}

func newCache[T any](ttl, retryDelay time.Duration) cache[T] {
	return cache[T]{ttl: ttl, retryDelay: retryDelay, entries: make(map[string]cached[T]), failures: make(map[string]failedFetch)}
}

// get returns the fresh cached value or fetches a new one. When the fetch
// fails, or failed within retryDelay, it also returns the expired value, if
// any, with expired set.
func (cache *cache[T]) get(ctx context.Context, now func() time.Time, key string, fetch func(context.Context, string) (T, error)) (value T, expired bool, err error) {
	cache.mu.Lock()
	entry, ok := cache.entries[key]
	failure, failed := cache.failures[key]
	cache.mu.Unlock()
	if ok && now().Sub(entry.fetchedAt) < cache.ttl {
		return entry.value, false, nil
	}
	if failed && now().Sub(failure.failedAt) < cache.retryDelay {
		return entry.value, ok, failure.err
	}
	result, err, _ := cache.group.Do(key, func() (any, error) {
		// Callers share this request, so one caller's cancellation must not
		// fail the others.
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
		defer cancel()
		value, err := fetch(fetchCtx, key)
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if err != nil {
			if cache.retryDelay > 0 {
				cache.failures[key] = failedFetch{err: err, failedAt: now()}
			}
			return nil, err
		}
		delete(cache.failures, key)
		cache.entries[key] = cached[T]{value: value, fetchedAt: now()}
		return value, nil
	})
	if err != nil {
		return entry.value, ok, err
	}
	return result.(T), false, nil
}

// futuresMarket caches the contracts of one futures market and their leverage
// brackets, each fetched all at once, and the mark prices of its contracts.
type futuresMarket[C any] struct {
	name     string
	exchange Futures[C]
	// symbol names a contract's symbol.
	symbol     func(C) string
	contracts  cache[map[string]C]
	brackets   cache[map[string]LeverageBracket]
	markPrices cache[float64]
	logger     *slog.Logger
	// bracketsFailure logs the failing requests of the brackets.
	bracketsFailure *logging.Failure
}

func newFuturesMarket[C any](name string, exchange Futures[C], symbol func(C) string, logger *slog.Logger) *futuresMarket[C] {
	return &futuresMarket[C]{
		name: name, exchange: exchange, symbol: symbol, logger: logger,
		contracts:       newCache[map[string]C](filtersTTL, 0),
		brackets:        newCache[map[string]LeverageBracket](filtersTTL, bracketsRetryDelay),
		markPrices:      newCache[float64](priceTTL, 0),
		bracketsFailure: logging.NewFailure(logger),
	}
}

// contract returns the contract of a base asset, its mark price, and its first
// leverage bracket, if known; ok is false when the market has no such trading
// contract or its filters or mark price are unavailable, which is logged.
func (futures *futuresMarket[C]) contract(ctx context.Context, now func() time.Time, baseAsset string) (contract C, markPrice float64, bracket *LeverageBracket, ok bool) {
	contracts, expired, err := futures.contracts.get(ctx, now, "", func(ctx context.Context, _ string) (map[string]C, error) {
		return futures.exchange.Contracts(ctx)
	})
	if err != nil && !expired {
		futures.logger.WarnContext(ctx, "futures contracts unavailable; serving grid limits without them", "market", futures.name, "base_asset", baseAsset, "error", err)
		return contract, 0, nil, false
	}
	contract, ok = contracts[baseAsset]
	var markErr error
	if ok {
		symbol := futures.symbol(contract)
		var brackets sync.WaitGroup
		brackets.Go(func() { bracket = futures.bracket(ctx, now, symbol) })
		// An expired mark price is never served: it bounds live orders.
		markPrice, _, markErr = futures.markPrices.get(ctx, now, symbol, futures.exchange.MarkPrice)
		brackets.Wait()
	}
	switch {
	case markErr != nil:
		futures.logger.WarnContext(ctx, "futures mark price unavailable; serving grid limits without it", "market", futures.name, "symbol", futures.symbol(contract), "error", markErr)
		return contract, 0, nil, false
	case err != nil:
		futures.logger.WarnContext(ctx, "futures contracts refresh failed; using the expired contracts", "market", futures.name, "base_asset", baseAsset, "error", err)
	}
	return contract, markPrice, bracket, ok
}

// bracket returns the first leverage bracket of a contract, or nil when it is
// unavailable. A failed request leaves the last fetched brackets.
func (futures *futuresMarket[C]) bracket(ctx context.Context, now func() time.Time, symbol string) *LeverageBracket {
	// fetchBrackets has logged the error.
	brackets, _, _ := futures.brackets.get(ctx, now, "", futures.fetchBrackets)
	bracket, ok := brackets[symbol]
	if !ok {
		return nil
	}
	return &bracket
}

// fetchBrackets requests the brackets of every contract and logs a failure
// once per request, not for every answer served without them.
func (futures *futuresMarket[C]) fetchBrackets(ctx context.Context, _ string) (map[string]LeverageBracket, error) {
	brackets, err := futures.exchange.LeverageBrackets(ctx)
	if err != nil {
		futures.bracketsFailure.Warn(ctx, "leverage brackets request failed; serving the last fetched ones, if any", "market", futures.name, "retry_in", bracketsRetryDelay.String(), "error", err)
		return nil, err
	}
	futures.bracketsFailure.Recover(ctx, "leverage brackets request recovered", "market", futures.name)
	return brackets, nil
}

// Service checks that a symbol is an active instrument and serves its limits
// from the per-symbol caches.
type Service struct {
	exchange    Exchange
	instruments Instruments
	now         func() time.Time
	prices      cache[float64]
	filters     cache[SpotFilters]
	logger      *slog.Logger
	usdm        *futuresMarket[UsdmContract]
	coinm       *futuresMarket[CoinmContract]
}

func New(exchange Exchange, usdm Futures[UsdmContract], coinm Futures[CoinmContract], instruments Instruments, logger *slog.Logger, options Options) *Service {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	logger = logger.With("module", "gridlimits")
	return &Service{
		exchange: exchange, instruments: instruments, now: now, logger: logger,
		prices:  newCache[float64](priceTTL, 0),
		filters: newCache[SpotFilters](filtersTTL, 0),
		usdm:    newFuturesMarket("USD-M", usdm, func(contract UsdmContract) string { return contract.Symbol }, logger),
		coinm:   newFuturesMarket("COIN-M", coinm, func(contract CoinmContract) string { return contract.Symbol }, logger),
	}
}

// Limits returns the current grid limits of a normalized symbol. A symbol
// that is not an active instrument is market.ErrInstrumentNotFound; a spot
// failure fails the request, a futures failure only leaves that market nil.
func (service *Service) Limits(ctx context.Context, symbol string) (Limits, error) {
	instrument, err := service.instruments.GetActiveInstrumentBySymbol(ctx, symbol)
	if err != nil {
		return Limits{}, err
	}
	limits := Limits{Symbol: instrument.Symbol}
	var futures sync.WaitGroup
	futures.Go(func() {
		if contract, markPrice, bracket, ok := service.usdm.contract(ctx, service.now, instrument.BaseAsset); ok {
			limits.Usdm = &UsdmLimits{MarkPrice: markPrice, Bracket: bracket, UsdmContract: contract}
		}
	})
	futures.Go(func() {
		if contract, markPrice, bracket, ok := service.coinm.contract(ctx, service.now, instrument.BaseAsset); ok {
			limits.Coinm = &CoinmLimits{MarkPrice: markPrice, Bracket: bracket, CoinmContract: contract}
		}
	})
	spot, err := service.spot(ctx, instrument.Symbol)
	futures.Wait()
	if err != nil {
		return Limits{}, err
	}
	limits.Spot = spot
	return limits, nil
}

func (service *Service) spot(ctx context.Context, symbol string) (SpotLimits, error) {
	var average float64
	var filters SpotFilters
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		// An expired average price is never served: it bounds live orders.
		average, _, err = service.prices.get(groupCtx, service.now, symbol, service.exchange.AveragePrice)
		return err
	})
	group.Go(func() error {
		value, expired, err := service.filters.get(groupCtx, service.now, symbol, service.exchange.SpotFilters)
		if err != nil && expired {
			service.logger.WarnContext(ctx, "price filters refresh failed; using the expired filters", "symbol", symbol, "error", err)
			err = nil
		}
		filters = value
		return err
	})
	if err := group.Wait(); err != nil {
		return SpotLimits{}, err
	}
	return SpotLimits{
		AveragePrice:      average,
		BidMultiplierDown: max(filters.BidMultiplierDown, filters.MultiplierDown),
		AskMultiplierUp:   stricterUp(filters.AskMultiplierUp, filters.MultiplierUp),
		MinPrice:          filters.MinPrice,
		MaxPrice:          filters.MaxPrice,
		TickSize:          filters.TickSize,
		MinQty:            filters.MinQty,
		StepSize:          filters.StepSize,
		MinNotional:       filters.MinNotional,
	}, nil
}

// stricterUp returns the smaller of two up multipliers, ignoring a missing
// (zero) one.
func stricterUp(first, second float64) float64 {
	if first == 0 || second == 0 {
		return max(first, second)
	}
	return min(first, second)
}
