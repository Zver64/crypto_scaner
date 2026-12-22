package chart_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"crypto-scanner/internal/chart"
	"crypto-scanner/internal/indicator"
	indicatortalib "crypto-scanner/internal/indicator/talib"
	"crypto-scanner/internal/market"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"
)

var chartTestStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// chartHistoryStub serves 30 closed candles per interval. A gated interval
// blocks its reads until the gate closes.
type chartHistoryStub struct {
	mu      sync.Mutex
	lists   map[market.CandleInterval]int
	gates   map[market.CandleInterval]chan struct{}
	entered chan market.CandleInterval
	// ignoreCancel keeps a gated read waiting for its gate when canceled, and
	// fail then fails it, like a read that outlives its subscription.
	ignoreCancel bool
	fail         bool
}

func newChartHistoryStub() *chartHistoryStub {
	return &chartHistoryStub{lists: map[market.CandleInterval]int{}, gates: map[market.CandleInterval]chan struct{}{}, entered: make(chan market.CandleInterval, 16)}
}

func (store *chartHistoryStub) GetActiveInstrumentBySymbol(_ context.Context, symbol string) (market.Instrument, error) {
	return market.Instrument{ID: 1, Symbol: symbol, Active: true}, nil
}

func (store *chartHistoryStub) ListCandlePage(ctx context.Context, _ int64, interval market.CandleInterval, _ *time.Time, limit int) (market.CandlePage, error) {
	store.mu.Lock()
	store.lists[interval]++
	gate := store.gates[interval]
	store.mu.Unlock()
	store.entered <- interval
	switch {
	case gate != nil && store.ignoreCancel:
		<-gate
	case gate != nil:
		select {
		case <-gate:
		case <-ctx.Done():
			return market.CandlePage{}, ctx.Err()
		}
	}
	if store.fail {
		return market.CandlePage{}, errors.New("storage unavailable")
	}
	candles := chartTestCandles(interval, 30)
	return market.CandlePage{Candles: candles[max(0, len(candles)-limit):]}, nil
}

func (store *chartHistoryStub) listCalls(interval market.CandleInterval) int {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.lists[interval]
}

func (store *chartHistoryStub) gate(interval market.CandleInterval) chan struct{} {
	gate := make(chan struct{})
	store.mu.Lock()
	store.gates[interval] = gate
	store.mu.Unlock()
	return gate
}

func TestLiveClientBuildsANewSubscriptionOnce(t *testing.T) {
	store := newChartHistoryStub()
	client, transport := newTestLiveClient(t, store)
	key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}

	subscribe(t, client, key, nil)
	client.Enqueue(marketlive.Message{Kind: marketlive.KindSubscribed, Key: key})
	client.Enqueue(marketlive.Message{Kind: marketlive.KindSnapshot, Key: key, Freshness: marketlive.FreshnessWaiting})

	if first := receiveChartMessage(t, transport); first.Message == nil || first.Message.Kind != marketlive.KindSubscribed {
		t.Fatalf("first delivery = %+v, want subscribed", first)
	}
	snapshot := receiveChartMessage(t, transport)
	if !isSnapshot(snapshot, 1, 30) {
		t.Fatalf("second delivery = %+v, want the first snapshot of 30 candles", snapshot)
	}
	expectNoChartMessage(t, transport)
	if calls := store.listCalls(market.IntervalHour); calls != 1 {
		t.Fatalf("history reads = %d, want 1", calls)
	}

	// Frames stay numbered across resubscriptions of the connection.
	client.Unsubscribe(key)
	subscribe(t, client, key, nil)
	client.Enqueue(marketlive.Message{Kind: marketlive.KindSnapshot, Key: key})
	if again := receiveChartMessage(t, transport); !isSnapshot(again, 2, 30) {
		t.Fatalf("delivery after resubscribing = %+v, want snapshot 2", again)
	}
}

func TestLiveClientMergesEventsQueuedDuringABuild(t *testing.T) {
	store := newChartHistoryStub()
	gate := store.gate(market.IntervalHour)
	client, transport := newTestLiveClient(t, store)
	key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
	selections := []indicator.Selection{{Type: indicatortalib.RSIType, Parameters: indicator.Parameters{"period": 14}}}

	subscribe(t, client, key, selections)
	client.Enqueue(marketlive.Message{Kind: marketlive.KindSnapshot, Key: key})
	<-store.entered
	forming := chartTestCandles(market.IntervalHour, 31)[30]
	for index := range 10 {
		trade := forming
		trade.Close += float64(index)
		client.Enqueue(marketlive.Message{Kind: marketlive.KindUpdate, Key: key, Candle: &marketlive.CandleState{Candle: trade}, Freshness: marketlive.FreshnessFresh})
	}
	client.Enqueue(marketlive.Message{Kind: marketlive.KindUpdate, Key: key, Candle: &marketlive.CandleState{Candle: forming, Final: true}, Freshness: marketlive.FreshnessFresh})
	close(gate)

	if first := receiveChartMessage(t, transport); !isSnapshot(first, 1, 30) {
		t.Fatalf("first delivery = %+v, want snapshot 1", first)
	}
	second := receiveChartMessage(t, transport)
	if !isSnapshot(second, 2, 31) {
		t.Fatalf("second delivery = %+v, want one snapshot with the final candle", second)
	}
	expectNoChartMessage(t, transport)
}

func TestLiveClientSendsNothingAfterASubscriptionEnds(t *testing.T) {
	for _, fail := range []bool{false, true} {
		store := newChartHistoryStub()
		store.ignoreCancel, store.fail = true, fail
		gate := store.gate(market.IntervalHour)
		client, transport := newTestLiveClient(t, store)
		key := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}

		subscribe(t, client, key, nil)
		client.Enqueue(marketlive.Message{Kind: marketlive.KindSnapshot, Key: key})
		<-store.entered
		client.Unsubscribe(key)
		close(gate)
		// The live service may still publish to recipients it captured earlier.
		client.Enqueue(marketlive.Message{Kind: marketlive.KindStatus, Key: key, Freshness: marketlive.FreshnessFresh})

		expectNoChartMessage(t, transport)
	}
}

func TestLiveClientBuildsKeysIndependently(t *testing.T) {
	store := newChartHistoryStub()
	gate := store.gate(market.IntervalHour)
	t.Cleanup(func() { close(gate) })
	client, transport := newTestLiveClient(t, store)
	hour := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalHour}
	day := kline.Key{Symbol: "BTCUSDT", Interval: market.IntervalDay}

	subscribe(t, client, hour, nil)
	subscribe(t, client, day, nil)
	client.Enqueue(marketlive.Message{Kind: marketlive.KindSnapshot, Key: hour})
	client.Enqueue(marketlive.Message{Kind: marketlive.KindSnapshot, Key: day})

	message := receiveChartMessage(t, transport)
	if message.key != day || !isSnapshot(message, 1, 30) {
		t.Fatalf("delivery = %+v, want the day snapshot while the hour build is blocked", message)
	}
}

// liveStub accepts every subscription; the tests publish its messages.
type liveStub struct{}

func (liveStub) RegisterClient(marketlive.Client) bool { return true }
func (liveStub) Subscribe(context.Context, marketlive.Client, string, market.CandleInterval) error {
	return nil
}
func (liveStub) Unsubscribe(string, kline.Key) {}
func (liveStub) RemoveClient(string)           {}

type delivery struct {
	key kline.Key
	chart.Output
}

// transportStub keeps the deliveries; the tests never let it overflow.
type transportStub chan delivery

func (transportStub) ID() string { return "test" }
func (transport transportStub) Deliver(key kline.Key, output chart.Output) bool {
	transport <- delivery{key, output}
	return true
}
func (transportStub) Close() {}

func newTestLiveClient(t *testing.T, store chart.Store) (*chart.LiveClient, transportStub) {
	t.Helper()
	transport := make(transportStub, 64)
	client, ok := newLiveTestService(t, store).NewLiveClient(liveStub{}, transport)
	if !ok {
		t.Fatal("client is not registered")
	}
	t.Cleanup(client.End)
	return client, transport
}

func subscribe(t *testing.T, client *chart.LiveClient, key kline.Key, configs []indicator.Selection) {
	t.Helper()
	if err := client.Subscribe(context.Background(), key, chart.DefaultRange, configs); err != nil {
		t.Fatal(err)
	}
}

func isSnapshot(got delivery, version int64, candles int) bool {
	return got.Frame != nil && got.Frame.Snapshot && got.Version == version && len(got.Frame.Page.Candles) == candles
}

func receiveChartMessage(t *testing.T, transport transportStub) delivery {
	t.Helper()
	select {
	case message := <-transport:
		return message
	case <-time.After(2 * time.Second):
		t.Fatal("no chart message")
		return delivery{}
	}
}

func expectNoChartMessage(t *testing.T, transport transportStub) {
	t.Helper()
	select {
	case message := <-transport:
		t.Fatalf("unexpected delivery %+v", message)
	case <-time.After(100 * time.Millisecond):
	}
}

func chartTestCandles(interval market.CandleInterval, count int) []market.Candle {
	candles := make([]market.Candle, count)
	open := chartTestStart
	for index := range candles {
		next := interval.NextOpenTime(open)
		price := 100 + float64(index%7)
		candles[index] = market.Candle{OpenTime: open, CloseTime: next.Add(-time.Millisecond), Open: price, High: price + 2, Low: price - 2, Close: price + 1}
		open = next
	}
	return candles
}
