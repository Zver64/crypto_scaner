package chart

import (
	"context"
	"sync"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"
)

// LiveCandles supplies the candle subscriptions live charts are built from.
type LiveCandles interface {
	RegisterClient(marketlive.Client) bool
	Subscribe(context.Context, marketlive.Client, string, market.CandleInterval) error
	Unsubscribe(string, kline.Key)
	RemoveClient(string)
}

// LiveTransport is the connection live charts are sent to. Its methods must
// not block.
type LiveTransport interface {
	// ID identifies the connection.
	ID() string
	// Deliver sends an output of the chart of key. It returns false once the
	// connection is closed, also because it could not keep up.
	Deliver(key kline.Key, output Output) bool
	// Close closes the connection, whose owner then calls LiveClient.End.
	Close()
}

// LiveClient runs the live charts of one connection. The charts are built
// outside the live service, one goroutine per subscribed key. Subscribe,
// Unsubscribe, and End must not be called concurrently.
type LiveClient struct {
	charts    *Service
	live      LiveCandles
	transport LiveTransport
	workers   sync.WaitGroup

	mu       sync.Mutex
	streams  map[kline.Key]*liveStream
	versions map[kline.Key]int64
}

// NewLiveClient registers a client of live that sends its charts to transport
// until End is called. It returns false when live is stopped.
func (service *Service) NewLiveClient(live LiveCandles, transport LiveTransport) (*LiveClient, bool) {
	client := &LiveClient{charts: service, live: live, transport: transport, streams: map[kline.Key]*liveStream{}, versions: map[kline.Key]int64{}}
	return client, live.RegisterClient(client)
}

// Subscribe starts the live chart of key with the newest limit candles, or
// changes the range and indicators of a subscribed one. It fails with the
// errors of the live service.
func (client *LiveClient) Subscribe(ctx context.Context, key kline.Key, limit int, configs []indicator.Selection) error {
	client.mu.Lock()
	stream, subscribed := client.streams[key]
	if !subscribed {
		stream = newLiveStream(ctx, key, limit, configs, func(output Output) bool { return client.deliver(key, output) })
		client.streams[key] = stream
	}
	client.mu.Unlock()
	if subscribed {
		if !stream.setRange(limit, configs) {
			client.transport.Close()
		}
		return nil
	}
	client.workers.Go(func() { stream.run(client.charts) })
	// The stream exists before its subscription, whose snapshot builds the
	// chart once.
	err := client.live.Subscribe(ctx, client, key.Symbol, key.Interval)
	if err != nil {
		client.drop(key)
	}
	return err
}

// Unsubscribe ends the live chart of key; nothing of it is sent afterwards.
func (client *LiveClient) Unsubscribe(key kline.Key) {
	client.live.Unsubscribe(client.ID(), key)
	client.drop(key)
}

// End ends every live chart and waits for them, since they may be reading
// storage.
func (client *LiveClient) End() {
	client.live.RemoveClient(client.ID())
	client.mu.Lock()
	streams := client.streams
	client.streams = map[kline.Key]*liveStream{}
	client.mu.Unlock()
	for _, stream := range streams {
		stream.stop()
	}
	client.workers.Wait()
}

func (client *LiveClient) drop(key kline.Key) {
	client.mu.Lock()
	stream := client.streams[key]
	delete(client.streams, key)
	client.mu.Unlock()
	if stream != nil {
		stream.stop()
	}
}

// ID identifies the client to the live service.
func (client *LiveClient) ID() string { return client.transport.ID() }

// Close closes the connection when the live service drops the client.
func (client *LiveClient) Close() { client.transport.Close() }

// Enqueue hands a live-service message to the stream of its key. Messages for
// keys without one are late deliveries of an ended subscription and are
// dropped. On false the live service drops the client.
func (client *LiveClient) Enqueue(message marketlive.Message) bool {
	client.mu.Lock()
	stream := client.streams[message.Key]
	client.mu.Unlock()
	return stream == nil || stream.enqueue(message)
}

// deliver numbers the frames of key and sends output. One stream of key at a
// time calls it.
func (client *LiveClient) deliver(key kline.Key, output Output) bool {
	if output.Frame != nil {
		client.mu.Lock()
		client.versions[key]++
		output.Version = client.versions[key]
		client.mu.Unlock()
	}
	return client.transport.Deliver(key, output)
}
