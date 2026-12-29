package httpapi

import (
	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"
)

// ChartService validates indicator selections, runs the live charts of a
// connection, and lists the indicator catalog clients draw.
type ChartService interface {
	Validate([]indicator.Selection) error
	NewLiveClient(chart.LiveCandles, chart.LiveTransport) (*chart.LiveClient, bool)
	Catalog(market.CandleInterval) (chart.Catalog, error)
}

// Deliver queues an output of the live chart of key.
func (client *liveSocketClient) Deliver(key kline.Key, output chart.Output) bool {
	switch {
	case output.Message != nil:
		return client.enqueueWire(liveWireMessage(*output.Message))
	case output.Err != nil:
		return client.enqueueWire(keyErrorMessage(key, LiveCandleServerMessageCodeUnavailable, "Chart history is unavailable"))
	}
	page, err := chartWirePage(output.Frame.Page, key.Interval)
	if err != nil {
		client.logger.Error("serialize chart frame failed", "module", "httpapi", "symbol", key.Symbol, "interval", string(key.Interval), "error", err)
		return client.enqueueWire(keyErrorMessage(key, LiveCandleServerMessageCodeUnavailable, "Chart history is unavailable"))
	}
	wire := liveWireMessage(marketlive.Message{Key: key, Freshness: output.Freshness})
	wire.Type = Update
	if output.Frame.Snapshot {
		wire.Type = Snapshot
	}
	wire.Chart, wire.Version = page, &output.Version
	return client.enqueueWire(wire)
}
