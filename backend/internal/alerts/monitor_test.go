package alerts

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	markettrade "crypto-scanner/internal/market/trade"
	"crypto-scanner/internal/outbox"
	"crypto-scanner/internal/telegramhtml"
)

// monitorStoreFake records the fired alerts and the messages stored with them.
type monitorStoreFake struct {
	fired    []int64
	messages []outbox.Message
}

func (*monitorStoreFake) ListEnabledAlerts(context.Context) ([]Alert, error) { return nil, nil }
func (s *monitorStoreFake) FireAlert(ctx context.Context, id, _ int64, message outbox.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.fired = append(s.fired, id)
	s.messages = append(s.messages, message)
	return nil
}
func (*monitorStoreFake) ListMonitoredSymbols(context.Context) ([]string, error) { return nil, nil }

type tradeFeedFake struct {
	sets    int
	symbols []string
	ready   chan struct{}
}

func newTradeFeedFake() *tradeFeedFake {
	return &tradeFeedFake{ready: make(chan struct{})}
}
func (feed *tradeFeedFake) Ready() <-chan struct{}              { return feed.ready }
func (feed *tradeFeedFake) Drain() []markettrade.Event          { return nil }
func (feed *tradeFeedFake) StatusesReady() <-chan struct{}      { return nil }
func (feed *tradeFeedFake) DrainStatuses() []markettrade.Status { return nil }
func (feed *tradeFeedFake) SetSymbols(symbols []string) {
	feed.sets++
	feed.symbols = append([]string(nil), symbols...)
}

// Compile-time guard for accidental widening of the persistence seam.
var _ MonitorStore = (*monitorStoreFake)(nil)

func TestMonitorSkipsUnchangedSubscriptions(t *testing.T) {
	feed := newTradeFeedFake()
	monitor := NewMonitor(&monitorStoreFake{}, feed, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	states := map[string]*symbolState{"ETHUSDT": {}, "BTCUSDT": {}}
	var subscribed []string
	monitor.syncSubscriptions(states, &subscribed)
	monitor.syncSubscriptions(states, &subscribed)
	if feed.sets != 1 {
		t.Fatalf("SetSymbols calls = %d, want 1", feed.sets)
	}
	if len(feed.symbols) != 2 || feed.symbols[0] != "BTCUSDT" || feed.symbols[1] != "ETHUSDT" {
		t.Fatalf("symbols = %v", feed.symbols)
	}
}

// An alert whose transaction the stop of the monitor interrupts is stored with
// its message before the monitor returns, and the delivery is woken.
func TestMonitorStoresTheMessageOfAnAlertFiredWhileStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		alert := Alert{ID: 1, UserID: 2, TelegramID: 12345, Version: 1, Symbol: "BTCUSDT", Target: "100"}
		store := &outageStore{down: true, alerts: map[int64]Alert{1: alert}}
		feed := &eventFeedFake{tradeFeedFake: newTradeFeedFake(), ready: make(chan struct{}, 1)}
		monitor := NewMonitor(store, feed, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
		stored := 0
		monitor.OnMessagesQueued(func() { stored = len(store.texts()) })
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- monitor.Run(ctx) }()
		feed.push(markettrade.Event{Symbol: "BTCUSDT", Price: "100", Low: "100", High: "100", TradeID: 1, Epoch: 1})
		synctest.Wait()
		store.recover()
		stop()
		<-done
		if got, want := store.texts(), messageText(telegramhtml.Coins{}, alert, "100"); !slices.Equal(got, []string{want}) || stored != 1 {
			t.Fatalf("stored %q and woke the delivery with %d stored, want %q once", got, stored, want)
		}
	})
}

// A target the price crossed while the connection was down fires on the first
// trade after it.
func TestMonitorTradeCrossingAcrossReconnects(t *testing.T) {
	store := &monitorStoreFake{}
	m := NewMonitor(store, nil, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	states := map[string]*symbolState{"BTCUSDT": {alerts: map[int64]Alert{1: {ID: 1, Version: 1, Symbol: "BTCUSDT", Target: "100"}}}}
	at := time.Now()
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "90", Low: "90", High: "90", TradeID: 1, Epoch: 1, EventTime: at})
	if len(store.fired) != 0 {
		t.Fatal("first event crossed without a baseline")
	}
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "110", Low: "110", High: "110", TradeID: 2, Epoch: 1, EventTime: at})
	if len(store.fired) != 1 {
		t.Fatalf("crossing fired %d alerts", len(store.fired))
	}
	states["BTCUSDT"].alerts[2] = Alert{ID: 2, Version: 1, Symbol: "BTCUSDT", Target: "100"}
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "90", Low: "90", High: "90", TradeID: 3, Epoch: 2, EventTime: at})
	if len(store.fired) != 2 {
		t.Fatal("crossing during the reconnect did not fire")
	}
	states["BTCUSDT"].alerts[3] = Alert{ID: 3, Version: 1, Symbol: "BTCUSDT", Target: "100"}
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "100", Low: "100", High: "100", TradeID: 4, Epoch: 2, EventTime: at})
	if len(store.fired) != 3 {
		t.Fatal("equality did not fire")
	}
	states["BTCUSDT"].alerts[4] = Alert{ID: 4, Version: 1, Symbol: "BTCUSDT", Target: "101"}
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "101", Low: "101", High: "101", TradeID: 4, Epoch: 2, EventTime: at})
	if len(store.fired) != 3 {
		t.Fatal("duplicate trade ID fired")
	}
}

// An alert created or edited while the connection is down, or after the last
// trade before that, is not compared with the price known before; the other
// alerts of the symbol are.
func TestMonitorAlertsAppliedDuringAGapIgnoreTheOldPrice(t *testing.T) {
	store := &monitorStoreFake{}
	m := NewMonitor(store, nil, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	states := map[string]*symbolState{"BTCUSDT": {alerts: map[int64]Alert{1: {ID: 1, Version: 1, Symbol: "BTCUSDT", Target: "95"}}}}
	m.trade(t.Context(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "90", Low: "90", High: "90", TradeID: 1, Epoch: 1})
	m.operation(t.Context(), states, liveOperation{apply: &Alert{ID: 2, Version: 1, Symbol: "BTCUSDT", Target: "95"}})
	disconnected(states, markettrade.Status{Symbols: []string{"BTCUSDT"}, Epoch: 1})
	m.operation(t.Context(), states, liveOperation{apply: &Alert{ID: 3, Version: 1, Symbol: "BTCUSDT", Target: "95"}})
	m.operation(t.Context(), states, liveOperation{apply: &Alert{ID: 4, Version: 1, Symbol: "BTCUSDT", Target: "90"}})
	if len(store.fired) != 0 {
		t.Fatal("an alert fired on the price known before the gap")
	}
	m.trade(t.Context(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "110", Low: "110", High: "110", TradeID: 2, Epoch: 2})
	if len(store.fired) != 1 {
		t.Fatalf("fired %d alerts, want only the one armed before the gap", len(store.fired))
	}
	if store.fired[0] != 1 || !strings.Contains(store.messages[0].Text, " 110 ") {
		t.Fatalf("fired %v with %+v, want alert 1 at 110", store.fired, store.messages)
	}
}

// Editing one user's alert keeps the symbol's baseline for the others; only
// the edited alert ignores the price traded before it was armed.
func TestMonitorApplyKeepsOtherAlertsCrossing(t *testing.T) {
	store := &monitorStoreFake{}
	m := NewMonitor(store, nil, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	at := time.Now()
	states := map[string]*symbolState{"BTCUSDT": {alerts: map[int64]Alert{
		1: {ID: 1, UserID: 1, Version: 1, Symbol: "BTCUSDT", Target: "200"},
		2: {ID: 2, UserID: 2, Version: 1, Symbol: "BTCUSDT", Target: "100"},
	}}}
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "90", Low: "90", High: "90", TradeID: 1, Epoch: 1, EventTime: at})
	edited := Alert{ID: 1, UserID: 1, Version: 2, Symbol: "BTCUSDT", Target: "95"}
	m.operation(context.Background(), states, liveOperation{apply: &edited})
	m.trade(context.Background(), states, markettrade.Event{Symbol: "BTCUSDT", Price: "110", Low: "110", High: "110", TradeID: 2, Epoch: 1, EventTime: at})
	if len(store.fired) != 1 {
		t.Fatalf("fired %d alerts, want only user B's", len(store.fired))
	}
	if store.fired[0] != 2 {
		t.Fatalf("fired alert %d, want 2", store.fired[0])
	}
}

// Changed reloads the monitored symbols, such as after an instrument is
// activated.
func TestMonitorChangedResubscribes(t *testing.T) {
	store := &reloadStoreFake{symbols: []string{"BTCUSDT"}}
	feed := &subscriptionFeedFake{tradeFeedFake: newTradeFeedFake(), sets: make(chan []string, 4)}
	monitor := NewMonitor(store, feed, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- monitor.Run(ctx) }()
	defer func() { stop(); <-done }()
	if got := <-feed.sets; !slices.Equal(got, []string{"BTCUSDT"}) {
		t.Fatalf("initial symbols = %v", got)
	}

	store.setSymbols([]string{"BTCUSDT", "ETHUSDT"})
	monitor.Changed()

	if got := <-feed.sets; !slices.Equal(got, []string{"BTCUSDT", "ETHUSDT"}) {
		t.Fatalf("symbols after Changed = %v", got)
	}
}

type reloadStoreFake struct {
	monitorStoreFake
	mu      sync.Mutex
	symbols []string
}

func (s *reloadStoreFake) ListMonitoredSymbols(context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.symbols), nil
}
func (s *reloadStoreFake) setSymbols(symbols []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.symbols = symbols
}

type subscriptionFeedFake struct {
	*tradeFeedFake
	sets chan []string
}

func (feed *subscriptionFeedFake) SetSymbols(symbols []string) { feed.sets <- slices.Clone(symbols) }

// Alerts triggered while the database does not answer fire exactly once, at
// the price that triggered them, as soon as it does, whatever is reloaded or
// traded meanwhile; one the user changed is dropped. Only the first of them
// waits for the database, so trades are processed throughout.
func TestMonitorFiresAlertsTriggeredDuringADatabaseOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &outageStore{down: true, alerts: map[int64]Alert{}}
		for id, target := range map[int64]string{1: "100", 2: "120", 3: "130"} {
			store.alerts[id] = Alert{ID: id, Version: 1, Symbol: "BTCUSDT", Target: target}
		}
		feed := &eventFeedFake{tradeFeedFake: newTradeFeedFake(), ready: make(chan struct{}, 1)}
		monitor := NewMonitor(store, feed, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- monitor.Run(ctx) }()
		defer func() { stop(); <-done }()
		tradeID := int64(0)
		trade := func(prices ...string) {
			for _, price := range prices {
				tradeID++
				feed.push(markettrade.Event{Symbol: "BTCUSDT", Price: price, Low: price, High: price, TradeID: tradeID, Epoch: 1})
			}
			synctest.Wait()
		}

		trade("90", "110")
		time.Sleep(10 * time.Second) // the first alert waits out its timeout
		trade("125")
		trade("135")
		if waiting := feed.waiting(); waiting != 0 || store.attempts() != 1 {
			t.Fatalf("%d trades wait for the database after %d attempts, want none after 1", waiting, store.attempts())
		}
		edited := Alert{ID: 3, Version: 2, Symbol: "BTCUSDT", Target: "200"}
		store.set(edited)
		monitor.Apply(edited)
		monitor.Changed()
		synctest.Wait()
		trade("90", "140")

		store.recover()
		time.Sleep(time.Minute)
		synctest.Wait()

		texts := store.texts()
		if len(texts) != 2 || !strings.Contains(texts[0], " 110 · target 100") || !strings.Contains(texts[1], " 125 · target 120") {
			t.Fatalf("stored messages %q, want alert 1 at 110 and alert 2 at 125", texts)
		}
		trade("210")
		if texts := store.texts(); len(texts) != 3 || !strings.Contains(texts[2], " 210 · target 200") {
			t.Fatalf("stored messages %q, want the edited alert at 210 too", texts)
		}
	})
}

// Everything the monitor still does after its stop ends within fireTimeout,
// also when the database hangs.
func TestMonitorStopsInTimeDuringADatabaseHang(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &outageStore{down: true, alerts: map[int64]Alert{1: {ID: 1, Version: 1, Symbol: "BTCUSDT", Target: "100"}}}
		feed := &eventFeedFake{tradeFeedFake: newTradeFeedFake(), ready: make(chan struct{}, 1)}
		monitor := NewMonitor(store, feed, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- monitor.Run(ctx) }()
		feed.push(markettrade.Event{Symbol: "BTCUSDT", Price: "100", Low: "100", High: "100", TradeID: 1, Epoch: 1})
		synctest.Wait()
		stop()
		stopped := time.Now()
		<-done
		if took := time.Since(stopped); took > fireTimeout {
			t.Fatalf("stopped after %s, want at most %s", took, fireTimeout)
		}
	})
}

// A trade made before the gap that reaches the monitor only during it says
// nothing about an alert created in the gap: it neither fires the alert nor
// becomes the price a crossing starts from.
func TestMonitorIgnoresOldTradesForAlertsCreatedDuringAGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &outageStore{alerts: map[int64]Alert{1: {ID: 1, Version: 1, Symbol: "BTCUSDT", Target: "105"}}}
		feed := &eventFeedFake{tradeFeedFake: newTradeFeedFake(), ready: make(chan struct{}, 1), statusReady: make(chan struct{}, 1)}
		monitor := NewMonitor(store, feed, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- monitor.Run(ctx) }()
		defer func() { stop(); <-done }()
		trade := func(price string, id, epoch int64) {
			feed.push(markettrade.Event{Symbol: "BTCUSDT", Price: price, Low: price, High: price, TradeID: id, Epoch: epoch})
			synctest.Wait()
		}
		create := func(id int64, target string) {
			alert := Alert{ID: id, Version: 1, Symbol: "BTCUSDT", Target: target}
			store.set(alert)
			monitor.Apply(alert)
			synctest.Wait()
		}

		trade("90", 1, 1)
		feed.disconnect("BTCUSDT", 1)
		synctest.Wait()
		create(2, "100")
		create(3, "91")
		trade("91", 2, 1)
		create(4, "91")
		trade("110", 3, 2)
		if texts := store.texts(); len(texts) != 1 || !strings.Contains(texts[0], " 110 · target 105") {
			t.Fatalf("stored messages %q, want only the alert set before the gap", texts)
		}
		trade("95", 4, 2)
		if texts := store.texts(); len(texts) != 2 || !strings.Contains(texts[1], " 95 · target 100") {
			t.Fatalf("stored messages %q, want the next crossing to fire the alert of the gap", texts)
		}
	})
}

// outageStore holds the alerts of BTCUSDT; while it is down, firing one hangs
// until its context ends.
type outageStore struct {
	mu       sync.Mutex
	down     bool
	calls    int
	alerts   map[int64]Alert
	messages []string
}

func (s *outageStore) ListEnabledAlerts(context.Context) ([]Alert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Values(s.alerts)), nil
}
func (s *outageStore) ListMonitoredSymbols(context.Context) ([]string, error) {
	return []string{"BTCUSDT"}, nil
}
func (s *outageStore) FireAlert(ctx context.Context, id, version int64, message outbox.Message) error {
	s.mu.Lock()
	s.calls++
	down := s.down
	s.mu.Unlock()
	if down {
		<-ctx.Done()
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.alerts[id].Version != version {
		return nil
	}
	delete(s.alerts, id)
	s.messages = append(s.messages, message.Text)
	return nil
}
func (s *outageStore) set(alert Alert) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.alerts[alert.ID] = alert
}
func (s *outageStore) recover() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = false
}
func (s *outageStore) attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}
func (s *outageStore) texts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.messages)
}

// eventFeedFake delivers the pushed trade events.
type eventFeedFake struct {
	*tradeFeedFake
	ready  chan struct{}
	mu     sync.Mutex
	events []markettrade.Event
	// statusReady signals statuses, for tests that use them.
	statusReady chan struct{}
	statuses    []markettrade.Status
}

func (feed *eventFeedFake) disconnect(symbol string, epoch int64) {
	feed.mu.Lock()
	feed.statuses = append(feed.statuses, markettrade.Status{Symbols: []string{symbol}, Epoch: epoch})
	feed.mu.Unlock()
	feed.statusReady <- struct{}{}
}
func (feed *eventFeedFake) StatusesReady() <-chan struct{} { return feed.statusReady }
func (feed *eventFeedFake) DrainStatuses() []markettrade.Status {
	feed.mu.Lock()
	defer feed.mu.Unlock()
	statuses := feed.statuses
	feed.statuses = nil
	return statuses
}

func (feed *eventFeedFake) push(event markettrade.Event) {
	feed.mu.Lock()
	feed.events = append(feed.events, event)
	feed.mu.Unlock()
	select {
	case feed.ready <- struct{}{}:
	default:
	}
}
func (feed *eventFeedFake) waiting() int {
	feed.mu.Lock()
	defer feed.mu.Unlock()
	return len(feed.events)
}
func (feed *eventFeedFake) Ready() <-chan struct{} { return feed.ready }
func (feed *eventFeedFake) Drain() []markettrade.Event {
	feed.mu.Lock()
	defer feed.mu.Unlock()
	events := feed.events
	feed.events = nil
	return events
}
