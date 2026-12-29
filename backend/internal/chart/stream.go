package chart

import (
	"context"
	"sync"
	"time"

	"crypto-scanner/internal/indicator"
	"crypto-scanner/internal/market/kline"
	marketlive "crypto-scanner/internal/market/live"
)

// maxPendingEvents bounds the events waiting for one live stream. Workers
// drain them all at once, so only a stuck client reaches it.
const maxPendingEvents = 64

// Output is one delivery of a live stream: a frame, a live-service message
// that carries no candle state, or a history failure the client must see.
type Output struct {
	Frame *Frame
	// Version numbers the frames of a key on one connection without gaps, also
	// across resubscriptions, so clients ignore late frames.
	Version int64
	// Freshness is the last known stream freshness, reported with frames.
	Freshness marketlive.Freshness
	Message   *marketlive.Message
	Err       error
}

type streamEvent struct {
	message      marketlive.Message
	rangeChanged bool
}

// liveStream builds the chart of one symbol and interval on its own goroutine.
// It merges the events queued during a build and builds a single frame for the
// strongest trigger among them, so a slow build never holds up the market
// stream.
type liveStream struct {
	key        kline.Key
	send       func(Output) bool
	wake       chan struct{}
	ctx        context.Context
	cancel     context.CancelFunc
	subscribed time.Time

	mu sync.Mutex
	// stopped is set by stop; nothing is sent after it.
	stopped bool
	limit   int
	configs []indicator.Selection
	// ranges counts the range changes, so a frame built for an earlier
	// range is recognized whatever changed.
	ranges  uint64
	pending []streamEvent
}

// newLiveStream creates a stream of the range that run serves until ctx ends,
// stop is called, or send, which must not block, returns false.
func newLiveStream(ctx context.Context, key kline.Key, limit int, configs []indicator.Selection, send func(Output) bool) *liveStream {
	ctx, cancel := context.WithCancel(ctx)
	return &liveStream{
		key: key, send: send, wake: make(chan struct{}, 1), ctx: ctx, cancel: cancel, subscribed: time.Now(),
		limit: limit, configs: configs,
	}
}

// stop ends the stream and cancels a build in progress without waiting for
// it. Nothing is sent once stop returned.
func (stream *liveStream) stop() {
	stream.cancel()
	stream.mu.Lock()
	stream.stopped = true
	stream.mu.Unlock()
}

// deliver sends output unless the stream was stopped, and reports whether the
// stream should go on.
func (stream *liveStream) deliver(output Output) bool {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	return stream.deliverLocked(output)
}

// deliverLocked is deliver for a caller that holds mu.
func (stream *liveStream) deliverLocked(output Output) bool {
	return !stream.stopped && stream.send(output)
}

// setRange changes the range and asks for a rebuilt snapshot of it. It
// returns false like enqueue.
func (stream *liveStream) setRange(limit int, configs []indicator.Selection) bool {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	stream.limit, stream.configs = limit, configs
	stream.ranges++
	return stream.enqueueLocked(streamEvent{rangeChanged: true})
}

// enqueue queues a live-service message. It returns false when the stream has
// too many pending events, so the client cannot keep up.
func (stream *liveStream) enqueue(message marketlive.Message) bool {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	return stream.enqueueLocked(streamEvent{message: message})
}

// enqueueLocked queues event and wakes run; the caller holds mu.
func (stream *liveStream) enqueueLocked(event streamEvent) bool {
	if len(stream.pending) >= maxPendingEvents {
		return false
	}
	stream.pending = append(stream.pending, event)
	select {
	case stream.wake <- struct{}{}:
	default:
	}
	return true
}

// run serves the stream; its first snapshot is driven by the snapshot of the
// live subscription.
func (stream *liveStream) run(service *Service) {
	defer stream.cancel()
	ctx, session := stream.ctx, service.NewLiveSession(stream.key.Symbol, stream.key.Interval)
	var freshness marketlive.Freshness
	delivered := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-stream.wake:
		}
		stream.mu.Lock()
		events := stream.pending
		stream.pending = nil
		limit, configs, ranges := stream.limit, stream.configs, stream.ranges
		stream.mu.Unlock()
		trigger, triggered := TriggerTrade, false
		for _, event := range events {
			if event.message.Freshness != "" {
				freshness = event.message.Freshness
			}
			next := TriggerRange
			if !event.rangeChanged {
				var ok bool
				if next, ok = session.Apply(event.message); !ok {
					if !stream.deliver(Output{Message: &event.message}) {
						return
					}
					continue
				}
			}
			trigger, triggered = max(trigger, next), true
		}
		if !triggered {
			continue
		}
		started := time.Now()
		frame, ok, err := session.Next(ctx, trigger, limit, configs)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !stream.deliver(Output{Err: err}) {
				return
			}
			continue
		}
		if !ok {
			continue
		}
		// A queued range change rebuilds the snapshot, so a frame of the old
		// range is never delivered after it was set.
		stream.mu.Lock()
		if stream.ranges != ranges {
			session.DropRange()
			stream.mu.Unlock()
			continue
		}
		sent := stream.deliverLocked(Output{Frame: &frame, Freshness: freshness})
		stream.mu.Unlock()
		if !sent {
			return
		}
		attributes := []any{"operation", "chart_frame", "symbol", stream.key.Symbol, "interval", string(stream.key.Interval),
			"limit", limit, "snapshot", frame.Snapshot, "events", len(events), "build_duration", time.Since(started)}
		switch {
		case frame.Snapshot && !delivered:
			delivered = true
			service.logger.InfoContext(ctx, "chart first snapshot sent", append(attributes, "since_subscribe", time.Since(stream.subscribed))...)
		case trigger == TriggerRange:
			service.logger.InfoContext(ctx, "chart range snapshot sent", attributes...)
		default:
			service.logger.DebugContext(ctx, "chart frame sent", attributes...)
		}
	}
}
