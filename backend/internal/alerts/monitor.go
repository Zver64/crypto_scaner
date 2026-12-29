package alerts

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"math/big"
	"slices"
	"time"

	markettrade "crypto-scanner/internal/market/trade"
	"crypto-scanner/internal/outbox"
	"crypto-scanner/internal/platform/backoff"
	"crypto-scanner/internal/platform/logging"
	"crypto-scanner/internal/telegramhtml"
)

const (
	// fireTimeout bounds the transaction that fires an alert and, together,
	// all those that follow the stop of the monitor.
	fireTimeout = 10 * time.Second
	// retryDelay and maxRetryDelay space the retries of a failed load.
	retryDelay    = 10 * time.Second
	maxRetryDelay = 5 * time.Minute
	// maxFireRetryDelay bounds how late an alert fires once the database
	// answers again.
	maxFireRetryDelay = time.Minute
)

type TriggerStore interface {
	ListEnabledAlerts(context.Context) ([]Alert, error)
	// FireAlert deletes the alert and stores message, only while the alert is
	// still at version; otherwise it changes nothing.
	FireAlert(ctx context.Context, id, version int64, message outbox.Message) error
}

type MonitorStore interface {
	TriggerStore
	ListMonitoredSymbols(context.Context) ([]string, error)
}

type liveOperation struct {
	apply                *Alert
	removeUser, removeID int64
}
type symbolState struct {
	// lastPrice is the baseline: the price of the last trade, kept through
	// reconnects, so the first trade after a gap is compared with it.
	lastPrice     string
	last          *big.Rat // lastPrice, parsed; nil before the first trade
	lastTradeID   int64
	lastEventTime time.Time
	epoch         int64
	// lostEpoch is the latest connection known to be lost, 0 for none; its
	// trades may still arrive.
	lostEpoch int64
	// fresh reports that lastPrice is current: the connection has not been
	// lost since that trade.
	fresh  bool
	alerts map[int64]Alert
	// armedAfterBaseline holds the alerts applied after the baseline trade;
	// the next trade checks them without the baseline price, which precedes
	// them. A true one was applied while the connection was down, so the
	// trades of the lost connection precede it too.
	armedAfterBaseline map[int64]bool
	// targets caches parsed alert targets, which are compared on every trade.
	targets map[string]*big.Rat
}

// startGap marks the baseline as no longer current after the connection was
// lost; the next trade is still compared with it.
func (s *symbolState) startGap() { s.fresh, s.lastTradeID = false, 0 }

// inGap reports that the connection is known to be lost and no trade of a
// later one has arrived.
func (s *symbolState) inGap() bool { return s.lostEpoch > 0 && s.lostEpoch >= s.epoch }

// target returns the parsed target of a, or nil when it is not a decimal.
func (s *symbolState) target(a Alert) *big.Rat {
	if value, ok := s.targets[a.Target]; ok {
		return value
	}
	value, ok := new(big.Rat).SetString(a.Target)
	if !ok {
		value = nil
	}
	if s.targets == nil {
		s.targets = map[string]*big.Rat{}
	}
	s.targets[a.Target] = value
	return value
}

// firing is a triggered alert that is not fired in the database yet, with the
// price and the time of the trade that triggered it.
type firing struct {
	alert Alert
	price string
	at    time.Time
}

type Monitor struct {
	store   MonitorStore
	feed    markettrade.Feed
	coins   telegramhtml.Coins
	logger  *slog.Logger
	ops     chan liveOperation
	refresh chan struct{}
	// firings wait to be stored, in order. After a failure retryFirings, nil
	// otherwise, delivers the time of the next attempt, and failedFirings
	// counts the failures in a row. Only Run's goroutine uses them.
	firings       []firing
	retryFirings  <-chan time.Time
	failedFirings int
	// messagesQueued is told that messages may have been stored.
	messagesQueued func()
	// loadFailure logs the recovery of loads of the alerts after a failure.
	loadFailure *logging.Failure
	// fireFailure logs the recovery of persisting fired alerts after a failure.
	fireFailure *logging.Failure
}

// NewMonitor creates a monitor that stores the messages about fired alerts,
// linking their coins with coins.
func NewMonitor(store MonitorStore, feed markettrade.Feed, coins telegramhtml.Coins, logger *slog.Logger) *Monitor {
	logger = logger.With("module", "alerts")
	return &Monitor{store: store, feed: feed, coins: coins, logger: logger, loadFailure: logging.NewFailure(logger), fireFailure: logging.NewFailure(logger), ops: make(chan liveOperation, 128), refresh: make(chan struct{}, 1), messagesQueued: func() {}}
}

// OnMessagesQueued sets the consumer of stored messages, which must not
// block. Call it before Run.
func (m *Monitor) OnMessagesQueued(listener func()) { m.messagesQueued = listener }

func (m *Monitor) Apply(a Alert) { copy := a; m.enqueue(liveOperation{apply: &copy}) }
func (m *Monitor) Remove(userID, id int64) {
	m.enqueue(liveOperation{removeUser: userID, removeID: id})
}

// enqueue never blocks the caller's request. A full queue, or a stopped
// monitor, falls back to a full reload: it reflects the committed change,
// including an immediate fire for a target equal to the current price.
func (m *Monitor) enqueue(op liveOperation) {
	select {
	case m.ops <- op:
	default:
		m.Changed()
	}
}

// Changed reloads the alerts and the monitored symbols, such as after access,
// favorites, or the active instruments change.
func (m *Monitor) Changed() {
	select {
	case m.refresh <- struct{}{}:
	default:
	}
}

// Run monitors price alerts until ctx is cancelled. It retries loading them
// until it succeeds.
func (m *Monitor) Run(ctx context.Context) error {
	states := map[string]*symbolState{}
	subscribed := []string(nil)
	for failures := 0; ; failures++ {
		err := m.reload(ctx, states, &subscribed)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return nil
		}
		m.loadFailure.Error(ctx, "initial price alerts load failed", "error", err)
		if backoff.Sleep(ctx, backoff.Exponential(retryDelay, maxRetryDelay, failures)) != nil {
			return nil
		}
	}
	m.loadFailure.Recover(ctx, "price alerts load recovered")
	// A failed refresh is retried until one succeeds; a refresh that a
	// change requests meanwhile replaces the pending retry.
	retry := time.NewTimer(retryDelay)
	retry.Stop()
	defer retry.Stop()
	failures := 0
	refresh := func() {
		if m.refreshAll(ctx, states, &subscribed) {
			retry.Stop()
			failures = 0
			return
		}
		retry.Reset(backoff.Exponential(retryDelay, maxRetryDelay, failures))
		failures++
	}
	for {
		select {
		case <-ctx.Done():
			// The last chance of the firings that the stop interrupted or
			// that wait for a retry.
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), fireTimeout)
			defer cancel()
			m.storeFirings(last)
			return nil
		case <-m.retryFirings:
			m.storeFirings(ctx)
		case <-retry.C:
			refresh()
		case <-m.refresh:
			refresh()
		case op := <-m.ops:
			m.operation(ctx, states, op)
			m.syncSubscriptions(states, &subscribed)
		case <-m.feed.StatusesReady():
			for _, status := range m.feed.DrainStatuses() {
				if !status.Connected {
					disconnected(states, status)
				}
			}
		case <-m.feed.Ready():
			for _, event := range m.feed.Drain() {
				m.trade(ctx, states, event)
			}
		}
	}
}

// disconnected starts a gap in the trades of the symbols of status, except
// those already trading on a later connection.
func disconnected(states map[string]*symbolState, status markettrade.Status) {
	for _, symbol := range status.Symbols {
		if s := states[symbol]; s != nil && status.Epoch >= s.epoch {
			s.lostEpoch = status.Epoch
			s.startGap()
		}
	}
}

// refreshAll applies queued operations before reloading, so an operation
// enqueued before a newer committed change can never overwrite the reload.
// It reports whether the reload succeeded.
func (m *Monitor) refreshAll(ctx context.Context, states map[string]*symbolState, subscribed *[]string) bool {
	for drained := false; !drained; {
		select {
		case op := <-m.ops:
			m.operation(ctx, states, op)
		default:
			drained = true
		}
	}
	if err := m.reload(ctx, states, subscribed); err != nil {
		m.loadFailure.Error(ctx, "refresh price alerts failed", "error", err)
		return false
	}
	m.loadFailure.Recover(ctx, "price alerts load recovered")
	return true
}

func (m *Monitor) reload(ctx context.Context, states map[string]*symbolState, subscribed *[]string) error {
	items, err := m.store.ListEnabledAlerts(ctx)
	if err != nil {
		return err
	}
	favorites, err := m.store.ListMonitoredSymbols(ctx)
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, v := range favorites {
		desired[v] = struct{}{}
	}
	next := map[string]map[int64]Alert{}
	for _, a := range items {
		if m.triggered(a) {
			continue
		}
		if next[a.Symbol] == nil {
			next[a.Symbol] = map[int64]Alert{}
		}
		next[a.Symbol][a.ID] = a
	}
	for symbol := range desired {
		s := states[symbol]
		if s == nil {
			s = &symbolState{alerts: map[int64]Alert{}}
			states[symbol] = s
		}
		incoming := next[symbol]
		if incoming == nil {
			incoming = map[int64]Alert{}
		}
		s.targets = nil
		var changed []Alert
		for id, alert := range incoming {
			if existing, ok := s.alerts[id]; !ok || existing.Version != alert.Version {
				changed = append(changed, alert)
			}
		}
		s.alerts = incoming
		if len(changed) > 0 {
			m.applied(ctx, s, changed...)
		}
	}
	for symbol := range states {
		if _, ok := desired[symbol]; !ok {
			delete(states, symbol)
		}
	}
	m.syncSubscriptions(states, subscribed)
	return nil
}

func (m *Monitor) syncSubscriptions(states map[string]*symbolState, subscribed *[]string) {
	symbols := make([]string, 0, len(states))
	for symbol := range states {
		symbols = append(symbols, symbol)
	}
	slices.Sort(symbols)
	if slices.Equal(symbols, *subscribed) {
		return
	}
	m.feed.SetSymbols(symbols)
	*subscribed = symbols
}
func (m *Monitor) operation(ctx context.Context, states map[string]*symbolState, op liveOperation) {
	if op.apply != nil {
		a := *op.apply
		if m.triggered(a) {
			return
		}
		s := states[a.Symbol]
		if s == nil {
			s = &symbolState{alerts: map[int64]Alert{}}
			states[a.Symbol] = s
		}
		// Versions only grow; an operation older than a reload is stale.
		if existing, ok := s.alerts[a.ID]; ok && existing.Version > a.Version {
			return
		}
		s.alerts[a.ID] = a
		m.applied(ctx, s, a)
		return
	}
	for _, s := range states {
		if a, ok := s.alerts[op.removeID]; ok && a.UserID == op.removeUser {
			delete(s.alerts, op.removeID)
		}
	}
}

// applied handles new or re-versioned alerts of s: a target equal to the
// price fires at once while that price is current, and no target may use the
// pre-change side of a crossing, so the next trade checks them without the
// baseline price. The baseline itself stays for the other alerts of the
// symbol.
func (m *Monitor) applied(ctx context.Context, s *symbolState, alerts ...Alert) {
	if s.armedAfterBaseline == nil {
		s.armedAfterBaseline = map[int64]bool{}
	}
	for _, a := range alerts {
		s.armedAfterBaseline[a.ID] = s.inGap()
		if !s.fresh {
			continue
		}
		if cmp, err := Compare(a.Target, s.lastPrice); err == nil && cmp == 0 {
			m.fire(ctx, s, a, s.lastPrice, s.lastEventTime)
		}
	}
}

// trade fires every alert whose target lies in the price range traded since
// the previous event, including the previous last price, so a target crossed
// between two trades, or while the connection was down, fires even when no
// trade printed it. A trade of a lost connection that arrives only during the
// gap does so too, but not for the alerts applied since.
func (m *Monitor) trade(ctx context.Context, states map[string]*symbolState, e markettrade.Event) {
	s := states[e.Symbol]
	if s == nil {
		return
	}
	if s.epoch != e.Epoch {
		s.startGap()
		s.epoch = e.Epoch
	}
	if s.fresh && e.TradeID <= s.lastTradeID {
		return
	}
	low, lowOK := new(big.Rat).SetString(e.Low)
	high, highOK := new(big.Rat).SetString(e.High)
	last, lastOK := new(big.Rat).SetString(e.Price)
	if !lowOK || !highOK || !lastOK {
		m.logger.WarnContext(ctx, "invalid trade event", "symbol", e.Symbol)
		return
	}
	tradedLow, tradedHigh := low, high
	if s.last != nil {
		if s.last.Cmp(low) < 0 {
			low = s.last
		}
		if s.last.Cmp(high) > 0 {
			high = s.last
		}
	}
	inGap := s.inGap()
	s.lastPrice, s.last, s.lastTradeID, s.lastEventTime, s.fresh = e.Price, last, e.TradeID, e.EventTime, !inGap
	for _, a := range s.alerts {
		from, to := low, high
		if armedInGap, ok := s.armedAfterBaseline[a.ID]; ok {
			if inGap && armedInGap {
				continue
			}
			from, to = tradedLow, tradedHigh
		}
		if target := s.target(a); target != nil && target.Cmp(from) >= 0 && target.Cmp(to) <= 0 {
			m.fire(ctx, s, a, e.Price, e.EventTime)
		}
	}
	maps.DeleteFunc(s.armedAfterBaseline, func(_ int64, armedInGap bool) bool { return !inGap || !armedInGap })
}

// fire queues the firing of a triggered alert and stores it at once, unless
// earlier firings wait for a retry.
func (m *Monitor) fire(ctx context.Context, s *symbolState, a Alert, price string, at time.Time) {
	delete(s.alerts, a.ID)
	m.firings = append(m.firings, firing{alert: a, price: price, at: at})
	if m.retryFirings == nil {
		m.storeFirings(ctx)
	}
}

// storeFirings stores the queued firings in order until one fails, which
// leaves it and the later ones for a retry, so an unanswering database holds
// up trades for one timeout per retry. One that the stop interrupted is not a
// failure: Run stores it before it returns.
func (m *Monitor) storeFirings(ctx context.Context) {
	m.retryFirings = nil
	for len(m.firings) > 0 {
		next := m.firings[0]
		if err := m.storeFiring(ctx, next); err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return
			}
			m.fireFailure.Error(ctx, "fire price alert failed", "alert_id", next.alert.ID, "event_time", next.at, "queued", len(m.firings), "error", err)
			m.retryFirings = time.After(backoff.Exponential(retryDelay, maxFireRetryDelay, m.failedFirings))
			m.failedFirings++
			return
		}
		m.fireFailure.Recover(ctx, "fire price alert recovered")
		m.failedFirings = 0
		m.firings = slices.Delete(m.firings, 0, 1)
	}
}

// storeFiring stores the message about a triggered alert and removes the
// alert in one transaction. The version check drops an alert that was
// changed, deleted, or already fired.
func (m *Monitor) storeFiring(ctx context.Context, item firing) error {
	ctx, cancel := context.WithTimeout(ctx, fireTimeout)
	defer cancel()
	err := m.store.FireAlert(ctx, item.alert.ID, item.alert.Version, outbox.Message{TelegramID: item.alert.TelegramID, Text: messageText(m.coins, item.alert, item.price)})
	// Even after a failure or without a change, since this or an earlier
	// transaction may have committed without an answer.
	m.messagesQueued()
	return err
}

// triggered reports that a, or a later version of it, is queued to fire, so
// it must not be armed again.
func (m *Monitor) triggered(a Alert) bool {
	return slices.ContainsFunc(m.firings, func(item firing) bool { return item.alert.ID == a.ID && item.alert.Version >= a.Version })
}
