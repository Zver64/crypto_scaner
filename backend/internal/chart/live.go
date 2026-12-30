package chart

import (
	"context"
	"fmt"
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
	states   map[time.Time]marketlive.CandleState
	closed   *history
	retryAt  time.Time
	// instrument is resolved by the first successful load.
	instrument *market.Instrument
	// calculation is the failure of calculating frames, which every stream
	// event repeats.
	calculation *logging.Failure
}

// NewLiveSession starts an empty session for one symbol and interval.
func (service *Service) NewLiveSession(symbol string, interval market.CandleInterval) *LiveSession {
	return &LiveSession{service: service, symbol: symbol, interval: interval, states: map[time.Time]marketlive.CandleState{}, calculation: logging.NewFailure(service.logger)}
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

// DropRange drops the closed range, e.g. after the client range changed, so
// the next frame rebuilds it. A failure in progress keeps its retry state.
func (session *LiveSession) DropRange() {
	session.closed = nil
}

// Next returns the frame for trigger. ok is false when nothing should be sent.
// A non-nil error must be reported to the client; it is returned once per
// failure and always for a range request.
func (session *LiveSession) Next(ctx context.Context, trigger Trigger, limit int, configs []indicator.Selection) (frame Frame, ok bool, err error) {
	cached := session.closed != nil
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
			session.closed, session.retryAt = &loaded, time.Time{}
		}
	}
	closed := session.closed
	pending := session.merge(closed)
	closed.keepNewest(rangeSize(limit))
	if pending != nil && len(closed.candles) > 0 && !session.interval.NextOpenTime(closed.candles[len(closed.candles)-1].OpenTime).Equal(pending.OpenTime) {
		pending = nil
	}
	if !rebuild && pending == nil {
		return Frame{}, false, nil
	}
	page, err := session.service.draw(closed, session.interval, pending, configs)
	if err != nil {
		if trigger == TriggerRange {
			return Frame{}, false, fmt.Errorf("%w: calculate: %w", ErrInvalidRequest, err)
		}
		if session.calculation.Mark() {
			session.service.logger.WarnContext(ctx, "chart calculation failed", "symbol", session.symbol, "interval", string(session.interval), "trigger", trigger.String(), "error", err)
		}
		return Frame{}, false, nil
	}
	session.calculation.Recover(ctx, "chart calculation recovered", "symbol", session.symbol, "interval", string(session.interval))
	if !rebuild {
		return Frame{Page: page.since(pending.OpenTime)}, true, nil
	}
	page.Candles = slices.Clone(page.Candles)
	return Frame{Page: page, Snapshot: true}, true, nil
}

// load reads the closed range. An extended range keeps its oldest candle when
// new closes shift the window, up to MaxRange.
func (session *LiveSession) load(ctx context.Context, limit int, configs []indicator.Selection, cached *history) (history, error) {
	ctx, cancel := context.WithTimeout(ctx, liveBuildTimeout)
	defer cancel()
	request := Request{Symbol: session.symbol, Interval: session.interval, Limit: limit, Indicators: configs}
	extended := cached != nil && limit > DefaultRange && len(cached.shown()) > 0
	if extended && len(cached.shown()) > limit {
		request.Limit = min(len(cached.shown()), MaxRange)
	}
	loaded, err := session.read(ctx, request)
	if err != nil || !extended || len(loaded.shown()) == 0 || !loaded.hasMore {
		return loaded, err
	}
	oldest := cached.shown()[0].OpenTime
	cursor := oldest
	for cursor.Before(loaded.shown()[0].OpenTime) && request.Limit < MaxRange {
		request.Limit++
		cursor = session.interval.NextOpenTime(cursor)
	}
	if cursor.After(oldest) {
		return session.read(ctx, request)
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
		cached.warmup < warmup || !cached.contiguous(session.interval) {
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
	reloaded.keepNewest(rangeSize(limit))
	// A full load reads exactly the largest lookback before the range.
	reloaded.trimWarmup(warmup)
	return reloaded, nil
}

// rangeSize is the most closed candles a range of limit shows. The initial
// range stays fixed; an extended one keeps its oldest candle but never exceeds
// the maximum chart range.
func rangeSize(limit int) int {
	if limit == DefaultRange {
		return limit
	}
	return MaxRange
}

// merge appends the final stream states that follow closed to it and returns
// the forming candle, nil when there is none. Final WS candles take precedence
// over stale REST history, while a persisted close wins over a delayed WS
// final. Until the previous candle is confirmed final, a newer trade still
// updates its price instead of opening the next candle.
func (session *LiveSession) merge(closed *history) *market.Candle {
	keys := make([]time.Time, 0, len(session.states))
	for key := range session.states {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, time.Time.Compare)
	var pending *market.Candle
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
			closed.candles = append(closed.candles, value)
		}
		if pending != nil && pending.OpenTime.Equal(key) {
			pending = nil
		}
	}
	return pending
}
