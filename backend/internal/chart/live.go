package chart

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market"
	marketlive "crypto-scanner/internal/market/live"
	"crypto-scanner/internal/platform/logging"
)

const (
	// A failed history build is retried on trades no more often than this.
	liveRetryDelay   = 10 * time.Second
	liveBuildTimeout = 5 * time.Second
	// tailReloadSize is how many of the newest closed candles a stream event
	// rereads from storage: those the live service may have changed.
	tailReloadSize = marketlive.MaxRetainedCandles
)

// Trigger is the stream event that asks a live session for a new frame.
// Triggers are ordered by strength, so a batch of events needs only one frame
// for the strongest of them.
type Trigger int

const (
	// TriggerTrade is a non-final update of the forming candle. It keeps the
	// closed range intact and yields a tail frame.
	TriggerTrade Trigger = iota
	// TriggerClose is a final candle from the stream. It rereads only the
	// newest stored candles of a complete cached range.
	TriggerClose
	// TriggerStream is a snapshot or correction, such as committed sync
	// history. It rebuilds the closed range.
	TriggerStream
	// TriggerRange is an explicit client range request. It always rebuilds
	// and always reports failures.
	TriggerRange
)

func (trigger Trigger) String() string {
	switch trigger {
	case TriggerTrade:
		return "trade"
	case TriggerClose:
		return "close"
	case TriggerStream:
		return "stream"
	case TriggerRange:
		return "range"
	}
	return fmt.Sprintf("trigger(%d)", int(trigger))
}

// Frame is one chart delivery. A snapshot replaces the client chart; a tail
// carries only the candles opened, and what of the shapes candles opened, at
// or after the open time of its first candle, which replace what the chart
// has from that time.
type Frame struct {
	Page     Page
	Snapshot bool
}

// LiveSession merges one stream's candle states with persisted closed history.
// Its frames share no memory with it, so later events do not change them.
// It is not safe for concurrent use.
type LiveSession struct {
	service  *Service
	symbol   string
	interval market.CandleInterval
	// states are the streamed candles storage may still lack.
	states map[time.Time]marketlive.CandleState
	closed *history
	// dropped reports that closed is no longer what the client has.
	dropped bool
	// calculated are the indicators over closed; nil until they are
	// calculated, and again once closed or the indicators no longer continue
	// what was calculated.
	calculated *calculation
	retryAt    time.Time
	// instrument is resolved by the first successful load.
	instrument *market.Instrument
	// calculationFailure is the failure of calculating frames, which every
	// stream event repeats.
	calculationFailure *logging.Failure
}

// NewLiveSession starts an empty session for one symbol and interval.
func (service *Service) NewLiveSession(symbol string, interval market.CandleInterval) *LiveSession {
	return &LiveSession{service: service, symbol: symbol, interval: interval, states: map[time.Time]marketlive.CandleState{}, calculationFailure: logging.NewFailure(service.logger)}
}

// Apply records a live-service message and returns the trigger for the next
// frame. ok is false for messages that carry no candle state, such as status.
func (session *LiveSession) Apply(message marketlive.Message) (trigger Trigger, ok bool) {
	switch {
	case message.Kind == marketlive.KindSnapshot:
		session.reset(message.Candles)
		return TriggerStream, true
	case message.Kind != marketlive.KindUpdate:
		return 0, false
	case message.Candle == nil:
		return TriggerStream, true
	}
	session.observe(*message.Candle)
	if message.Candle.Final {
		return TriggerClose, true
	}
	return TriggerTrade, true
}

// reset replaces the stream states with a snapshot.
func (session *LiveSession) reset(states []marketlive.CandleState) {
	session.states = make(map[time.Time]marketlive.CandleState, len(states))
	for _, state := range states {
		session.states[state.Candle.OpenTime] = state
	}
}

// observe records one streamed candle; a final state is never downgraded.
func (session *LiveSession) observe(state marketlive.CandleState) {
	if old := session.states[state.Candle.OpenTime]; !old.Final || state.Final {
		session.states[state.Candle.OpenTime] = state
	}
}

// DropRange makes the next frame rebuild the closed range, e.g. after the
// client range changed. A failure in progress keeps its retry state.
func (session *LiveSession) DropRange() {
	session.dropped = true
}

// Next returns the frame for trigger. ok is false when nothing should be sent.
// limit and configs change only with TriggerRange or after DropRange.
// A non-nil error must be reported to the client; it is returned once per
// failure and always for a range request.
func (session *LiveSession) Next(ctx context.Context, trigger Trigger, limit int, configs []indicator.Selection) (frame Frame, ok bool, err error) {
	cached := session.closed != nil && !session.dropped
	rebuild := !cached || trigger != TriggerTrade
	if !cached && trigger == TriggerTrade && time.Now().Before(session.retryAt) {
		return Frame{}, false, nil
	}
	if rebuild {
		var loaded history
		var err error
		if cached && trigger == TriggerClose {
			loaded, err = session.reloadTail(ctx, limit, configs, session.closed)
		} else {
			loaded, err = session.load(ctx, limit, configs, session.closed)
		}
		if err != nil && ctx.Err() != nil {
			// The client is gone; its cancellation is not a history failure.
			return Frame{}, false, nil
		}
		if err != nil {
			failing := !session.retryAt.IsZero()
			session.retryAt = time.Now().Add(liveRetryDelay)
			session.service.logger.WarnContext(ctx, "chart history build failed", "symbol", session.symbol, "interval", string(session.interval), "error", err)
			if !cached || trigger == TriggerRange {
				if !failing || trigger == TriggerRange {
					return Frame{}, false, err
				}
				return Frame{}, false, nil
			}
			// Keep the last closed range; final WS candles below still advance
			// it, and the result is delivered as a snapshot.
		} else {
			session.closed, session.dropped, session.retryAt = &loaded, false, time.Time{}
			session.forgetStored()
		}
	}
	closed := session.closed
	pending, extended := session.merge(closed)
	closed.keepNewest(MaxRange)
	if rebuild || extended {
		session.continueCalculation(configs)
	}
	if pending != nil && len(closed.candles) > 0 && !session.interval.NextOpenTime(closed.candles[len(closed.candles)-1].OpenTime).Equal(pending.OpenTime) {
		pending = nil
	}
	if !rebuild && pending == nil {
		return Frame{}, false, nil
	}
	from := 0
	if !rebuild {
		from = len(closed.shown())
	}
	page, err := session.draw(pending, from, configs)
	if err != nil {
		if trigger == TriggerRange {
			return Frame{}, false, fmt.Errorf("%w: calculate: %w", ErrInvalidRequest, err)
		}
		if session.calculationFailure.Mark() {
			session.service.logger.WarnContext(ctx, "chart calculation failed", "symbol", session.symbol, "interval", string(session.interval), "trigger", trigger.String(), "error", err)
		}
		return Frame{}, false, nil
	}
	session.calculationFailure.Recover(ctx, "chart calculation recovered", "symbol", session.symbol, "interval", string(session.interval))
	return Frame{Page: page, Snapshot: rebuild}, true, nil
}

// continueCalculation calculates the candles that closed since the last
// calculation. It drops the calculation, for draw to make a new one, when the
// candles or the indicators changed otherwise.
func (session *LiveSession) continueCalculation(configs []indicator.Selection) {
	if session.calculated == nil {
		return
	}
	// A new calculation repeats a failure and reports it.
	if !session.calculated.continuedBy(session.closed, configs) || session.calculated.advance(session.closed) != nil {
		session.calculated = nil
	}
}

// draw draws the closed range followed by the forming candle from the index
// from of the range on, calculating the closed range when no calculation
// continued to it.
func (session *LiveSession) draw(forming *market.Candle, from int, configs []indicator.Selection) (Page, error) {
	if session.calculated == nil {
		calculated, err := session.service.calculate(session.interval, session.closed, configs)
		if err != nil {
			return Page{}, err
		}
		session.calculated = calculated
	}
	return session.service.draw(session.closed, session.interval, session.calculated, forming, from)
}

// forgetStored drops the states of the candles up to the newest stored one,
// which was just loaded: merge skips them. A final state storage still lacks
// stays, because the next load would lose its candle.
func (session *LiveSession) forgetStored() {
	if stored := session.closed.candles; len(stored) > 0 {
		newest := stored[len(stored)-1].OpenTime
		maps.DeleteFunc(session.states, func(open time.Time, _ marketlive.CandleState) bool { return !open.After(newest) })
	}
}

// load reads the closed range. The range keeps its oldest candle however many
// candles close, up to MaxRange, unless the client asks for a smaller one.
// After an outage longer than one read, the initial range starts anew with the
// newest candles, and a longer one is read again back to its oldest candle.
func (session *LiveSession) load(ctx context.Context, limit int, configs []indicator.Selection, cached *history) (history, error) {
	ctx, cancel := context.WithTimeout(ctx, liveBuildTimeout)
	defer cancel()
	request := Request{Symbol: session.symbol, Interval: session.interval, Limit: limit, Indicators: configs}
	if cached == nil || limit < cached.limit {
		return session.read(ctx, request)
	}
	request.Limit = max(limit, len(cached.shown()))
	loaded, err := session.read(ctx, request)
	if err != nil {
		return loaded, err
	}
	if !loaded.meets(cached, session.interval) {
		if limit <= DefaultRange {
			request.Limit = limit
			return session.read(ctx, request)
		}
		cursor, first := cached.shown()[0].OpenTime, loaded.shown()[0].OpenTime
		for ; cursor.Before(first) && request.Limit < MaxRange; request.Limit++ {
			cursor = session.interval.NextOpenTime(cursor)
		}
		if loaded, err = session.read(ctx, request); err != nil {
			return loaded, err
		}
	}
	loaded.limit = limit
	if loaded.meets(cached, session.interval) {
		loaded.extend(cached)
	}
	return loaded, nil
}

// read reads the closed range, resolving the symbol only once per session.
func (session *LiveSession) read(ctx context.Context, request Request) (history, error) {
	loaded, err := session.service.load(ctx, session.instrument, request)
	if err == nil {
		session.instrument = &loaded.instrument
	}
	return loaded, err
}

// reloadTail rereads only the newest closed candles of the cached range after
// a candle closes. An incomplete range or warm-up may have been backfilled and
// a gap repaired in storage since, so those fall back to a full load, as does
// a tail that does not line up. Older corrections arrive as stream snapshots.
func (session *LiveSession) reloadTail(ctx context.Context, limit int, configs []indicator.Selection, cached *history) (history, error) {
	warmup, err := session.service.warmup(configs)
	if err != nil || session.instrument == nil || len(cached.shown()) < max(limit, tailReloadSize) ||
		cached.origin < warmup || !cached.contiguous(session.interval) {
		return session.load(ctx, limit, configs, cached)
	}
	loadCtx, cancel := context.WithTimeout(ctx, liveBuildTimeout)
	defer cancel()
	tail, err := session.service.store.ListCandlePage(loadCtx, session.instrument.ID, session.interval, nil, tailReloadSize)
	if err != nil {
		return history{}, fmt.Errorf("list chart tail: %w", err)
	}
	reloaded := *cached
	if !reloaded.replaceTail(tail.Candles) {
		return session.load(ctx, limit, configs, cached)
	}
	return reloaded, nil
}

// merge appends the final stream states that follow closed to it, reporting in
// extended whether there were any, and returns the forming candle, nil when
// there is none. Final WS candles take precedence over stale REST history,
// while a persisted close wins over a delayed WS final. Until the previous
// candle is confirmed final, a newer trade still updates its price instead of
// opening the next candle.
func (session *LiveSession) merge(closed *history) (pending *market.Candle, extended bool) {
	keys := slices.SortedFunc(maps.Keys(session.states), time.Time.Compare)
	for _, key := range keys {
		state := session.states[key]
		value := state.Candle
		if !state.Final {
			if len(closed.candles) > 0 && !key.After(closed.candles[len(closed.candles)-1].OpenTime) {
				continue
			}
			if pending == nil {
				pending = &value
			} else if value.OpenTime.After(pending.OpenTime) {
				// Keep the candle valid as the newer price leaves its range.
				pending.Close = value.Close
				pending.High = max(pending.High, value.High)
				pending.Low = min(pending.Low, value.Low)
			}
			continue
		}
		if len(closed.candles) == 0 || session.interval.NextOpenTime(closed.candles[len(closed.candles)-1].OpenTime).Equal(key) {
			closed.candles, extended = append(closed.candles, value), true
		}
		if pending != nil && pending.OpenTime.Equal(key) {
			pending = nil
		}
	}
	return pending, extended
}
