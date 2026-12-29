package binance

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/logging"
	"crypto-scanner/internal/platform/numeric"

	connector "github.com/binance/binance-connector-go"
	"golang.org/x/time/rate"
)

const spotPermission = "SPOT"

// Exchange adapts the official Binance connector to market domain values.
// Connector request and response types do not leave this package.
type Exchange struct {
	client    *connector.Client
	transport *retryTransport
	logger    *slog.Logger
	// unknownStatuses are the unknown statuses met, each warned about once.
	unknownStatuses *logging.Failures[string]
}

// Options configures the shared public Binance HTTP policy.
type Options struct {
	BaseURL        string
	HTTPClient     *http.Client
	RetryAttempts  int
	RetryBaseDelay time.Duration
	// RequestTimeout bounds each attempt including its response body.
	RequestTimeout time.Duration
	// Limiter meters request weight per second; its burst must cover the
	// heaviest request (exchange information, weight 20).
	Limiter              *rate.Limiter
	HistoryRepairLimiter *rate.Limiter
}

// New creates a Binance Spot adapter whose discovery and candle calls share
// one limiter and retry policy. Zero options select the official endpoint.
func New(logger *slog.Logger, options Options) *Exchange {
	if options.BaseURL == "" {
		options.BaseURL = "https://api.binance.com"
	}
	if options.HTTPClient == nil {
		options.HTTPClient = http.DefaultClient
	}
	if options.RetryAttempts < 1 {
		options.RetryAttempts = 5
	}
	if options.RetryBaseDelay <= 0 {
		options.RetryBaseDelay = 200 * time.Millisecond
	}
	if options.RequestTimeout <= 0 {
		options.RequestTimeout = 30 * time.Second
	}
	if options.Limiter == nil {
		// Conservative until exchange information reports the real budget.
		options.Limiter = rate.NewLimiter(rate.Limit(20), 40)
	}
	if options.HistoryRepairLimiter == nil {
		// Historical prefix repair is deliberately conservative and shared by
		// every profile and worker using this Exchange instance.
		options.HistoryRepairLimiter = rate.NewLimiter(rate.Limit(1), 1)
	}
	logger = logger.With("module", "binance_exchange")
	client := connector.NewClient("", "", options.BaseURL)
	httpClient := *options.HTTPClient
	baseTransport := options.HTTPClient.Transport
	if baseTransport == nil {
		baseTransport = http.DefaultTransport
	}
	transport := &retryTransport{
		base: baseTransport, limiter: options.Limiter, repairLimiter: options.HistoryRepairLimiter,
		attempts: options.RetryAttempts, baseDelay: options.RetryBaseDelay, timeout: options.RequestTimeout,
		rateLimit: logging.NewFailure(logger),
	}
	httpClient.Transport = transport
	client.HTTPClient = &httpClient
	return &Exchange{client: client, transport: transport, logger: logger, unknownStatuses: logging.NewFailures[string](logger)}
}

// RetryCount returns the cumulative number of retry attempts made by this adapter.
func (exchange *Exchange) RetryCount() uint64 { return exchange.transport.retryCount.Load() }

// ListInstruments returns a complete Binance Spot/USDT discovery snapshot.
func (exchange *Exchange) ListInstruments(ctx context.Context) ([]market.Instrument, error) {
	response, err := exchange.client.NewExchangeInfoService().Permissions(spotPermission).Do(ctx)
	if err != nil {
		return nil, fmt.Errorf("list Binance Spot exchange information: %w", err)
	}
	exchange.applyRateLimits(response.RateLimits)

	items := make([]market.Instrument, 0, len(response.Symbols))
	seen := make(map[string]struct{}, len(response.Symbols))
	for index, symbol := range response.Symbols {
		if symbol == nil {
			return nil, fmt.Errorf("Binance Spot exchange information contains an empty symbol at index %d", index)
		}
		item := market.Instrument{
			Symbol:     market.NormalizeSymbol(symbol.Symbol),
			BaseAsset:  strings.ToUpper(strings.TrimSpace(symbol.BaseAsset)),
			QuoteAsset: strings.ToUpper(strings.TrimSpace(symbol.QuoteAsset)),
			Status:     strings.ToUpper(strings.TrimSpace(symbol.Status)),
		}
		if item.Symbol == "" || item.BaseAsset == "" || item.QuoteAsset == "" || item.Status == "" {
			return nil, fmt.Errorf("Binance Spot exchange information contains an incomplete symbol at index %d", index)
		}
		if item.QuoteAsset != "USDT" {
			continue
		}
		spot, err := supportsSpot(symbol)
		if err != nil {
			return nil, fmt.Errorf("Binance Spot exchange information contains an incomplete symbol %q: %w", item.Symbol, err)
		}
		if !spot {
			continue
		}
		if _, exists := seen[item.Symbol]; exists {
			return nil, fmt.Errorf("Binance Spot exchange information contains duplicate symbol %q", item.Symbol)
		}
		seen[item.Symbol] = struct{}{}
		active, knownStatus := spotStatusActive(item.Status)
		if !knownStatus {
			// A status Binance introduces later keeps the symbol inactive.
			if exchange.unknownStatuses.Mark(item.Status) {
				exchange.logger.WarnContext(ctx, "Binance Spot symbol has an unknown status and stays inactive", "operation", "list_instruments", "symbol", item.Symbol, "status", item.Status)
			}
		}
		item.Active = active
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("Binance Spot exchange information contains no USDT instruments")
	}
	return items, nil
}

func (exchange *Exchange) applyRateLimits(limits []*connector.RateLimit) {
	for _, limit := range limits {
		if limit == nil || limit.RateLimitType != "REQUEST_WEIGHT" || limit.Interval != "MINUTE" || limit.Limit <= 0 {
			continue
		}
		// Keep ten percent headroom for other users of the public IP.
		exchange.transport.weightLimit.Store(int64(limit.Limit))
		exchange.transport.limiter.SetLimit(rate.Limit(float64(limit.Limit) * 0.9 / 60))
		return
	}
}

// ListClosedCandles returns Binance klines that are complete at the request's
// exclusive cutoff. Connector response types remain confined to this adapter.
func (exchange *Exchange) ListClosedCandles(ctx context.Context, request market.CandleRequest) ([]market.Candle, error) {
	symbol := market.NormalizeSymbol(request.Symbol)
	if symbol == "" {
		return nil, fmt.Errorf("list Binance candles: symbol is required")
	}
	if !request.Interval.Valid() {
		return nil, fmt.Errorf("list Binance candles for %s: unsupported interval %q", symbol, request.Interval)
	}
	if request.Limit <= 0 || request.Limit > 1000 {
		return nil, fmt.Errorf("list Binance candles for %s: limit must be between 1 and 1000", symbol)
	}
	if request.ClosedBefore.IsZero() || request.ClosedBefore.UnixMilli() <= 0 {
		return nil, fmt.Errorf("list Binance candles for %s: closed-before cutoff is required", symbol)
	}
	boundary := request.Interval.OpenTime(request.ClosedBefore)
	if boundary.UnixMilli() <= 0 {
		return nil, fmt.Errorf("list Binance candles for %s: closed-before cutoff must follow the Unix epoch", symbol)
	}

	service := exchange.client.NewKlinesService().
		Symbol(symbol).
		Interval(string(request.Interval)).
		Limit(request.Limit).
		EndTime(uint64(boundary.UnixMilli() - 1))
	if request.AfterOpenTime != nil {
		start := request.AfterOpenTime.UTC().UnixMilli() + 1
		if start <= 0 || start >= boundary.UnixMilli() {
			return nil, fmt.Errorf("list Binance candles for %s: after-open-time must precede the current UTC interval", symbol)
		}
		service.StartTime(uint64(start))
	}
	if request.HistoryRepair {
		ctx = context.WithValue(ctx, historyRepairContextKey{}, true)
	}
	response, err := service.Do(ctx)
	if err != nil {
		return nil, fmt.Errorf("list Binance candles for %s: %w", symbol, err)
	}

	items := make([]market.Candle, 0, len(response))
	for index, kline := range response {
		candle, err := candleFromKline(kline, request.Interval)
		if err != nil {
			return nil, fmt.Errorf("list Binance candles for %s: kline %d: %w", symbol, index, err)
		}
		if candle.CloseTime.Before(request.ClosedBefore) {
			items = append(items, candle)
		}
	}
	return items, nil
}

// CurrentCandle returns the newest Binance kline of the symbol, which is the
// forming one while the symbol trades.
func (exchange *Exchange) CurrentCandle(ctx context.Context, symbol string, interval market.CandleInterval) (market.Candle, error) {
	symbol = market.NormalizeSymbol(symbol)
	if symbol == "" {
		return market.Candle{}, fmt.Errorf("get current Binance candle: symbol is required")
	}
	if !interval.Valid() {
		return market.Candle{}, fmt.Errorf("get current Binance candle for %s: unsupported interval %q", symbol, interval)
	}
	response, err := exchange.client.NewKlinesService().Symbol(symbol).Interval(string(interval)).Limit(1).Do(ctx)
	if err != nil {
		return market.Candle{}, fmt.Errorf("get current Binance candle for %s: %w", symbol, err)
	}
	if len(response) == 0 {
		return market.Candle{}, fmt.Errorf("get current Binance candle for %s: no klines", symbol)
	}
	candle, err := candleFromKline(response[len(response)-1], interval)
	if err != nil {
		return market.Candle{}, fmt.Errorf("get current Binance candle for %s: %w", symbol, err)
	}
	return candle, nil
}

// candleFromKline converts a connector kline to a domain candle.
func candleFromKline(kline *connector.KlinesResponse, interval market.CandleInterval) (market.Candle, error) {
	if kline == nil {
		return market.Candle{}, fmt.Errorf("empty kline")
	}
	values := []string{kline.Open, kline.High, kline.Low, kline.Close, kline.Volume, kline.QuoteAssetVolume}
	converted := make([]float64, len(values))
	for index, value := range values {
		number, err := numeric.ParseFinite(value)
		if err != nil {
			return market.Candle{}, fmt.Errorf("invalid numeric value %q", value)
		}
		converted[index] = number
	}
	if kline.NumberOfTrades > math.MaxInt64 {
		return market.Candle{}, fmt.Errorf("trade count exceeds int64")
	}
	return market.Candle{
		Interval: interval, OpenTime: time.UnixMilli(int64(kline.OpenTime)).UTC(), CloseTime: time.UnixMilli(int64(kline.CloseTime)).UTC(),
		Open: converted[0], High: converted[1], Low: converted[2], Close: converted[3], Volume: converted[4],
		QuoteAssetVolume: converted[5], TradeCount: int64(kline.NumberOfTrades),
	}, nil
}

func spotStatusActive(status string) (active, known bool) {
	switch status {
	case "TRADING":
		return true, true
	case "PRE_TRADING", "POST_TRADING", "END_OF_DAY", "HALT", "AUCTION_MATCH", "BREAK":
		return false, true
	default:
		return false, false
	}
}

func supportsSpot(symbol *connector.SymbolInfo) (bool, error) {
	if symbol.IsSpotTradingAllowed {
		return true, nil
	}
	hasPermissionMetadata := false
	for _, permission := range symbol.Permissions {
		if strings.TrimSpace(permission) != "" {
			hasPermissionMetadata = true
		}
		if strings.EqualFold(permission, spotPermission) {
			return true, nil
		}
	}
	for _, set := range symbol.PermissionSets {
		for _, permission := range set {
			if strings.TrimSpace(permission) != "" {
				hasPermissionMetadata = true
			}
			if strings.EqualFold(permission, spotPermission) {
				return true, nil
			}
		}
	}
	if !hasPermissionMetadata {
		return false, fmt.Errorf("missing Spot permission metadata")
	}
	return false, nil
}
