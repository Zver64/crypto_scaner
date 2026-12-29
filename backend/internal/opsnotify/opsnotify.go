// Package opsnotify delivers the process's error log records to the
// administrator when they recur, so a lasting failure reaches them and a
// passing one does not. Records marked logging.Urgent need not recur.
package opsnotify

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"crypto-scanner/internal/platform/logging"
	"crypto-scanner/internal/telegramhtml"
)

const (
	queueSize = 256
	// maxLineLength caps each line of a message, so one long line cannot
	// push the message and the other attributes past Telegram's limit.
	maxLineLength = 1000
	// threshold records of one module and message within window reach the
	// administrator; they are then silent for quietPeriod.
	threshold   = 3
	window      = 5 * time.Minute
	quietPeriod = time.Hour
	cleanPeriod = time.Minute
)

// Queue buffers forwarded log records until the Notifier runs.
type Queue struct {
	records chan slog.Record
	dropped atomic.Int64
}

func NewQueue() *Queue {
	return &Queue{records: make(chan slog.Record, queueSize)}
}

// Forward never blocks: a record that does not fit is counted and dropped.
func (q *Queue) Forward(record slog.Record) {
	select {
	case q.records <- record:
	default:
		q.dropped.Add(1)
	}
}

// Sender delivers one message to the administrator.
type Sender interface {
	SendAdministratorMessage(ctx context.Context, text string) error
}

// group holds the recent records of one module and message.
type group struct {
	// recent are the times of its records within window, not yet sent.
	recent []time.Time
	latest slog.Record
	// sent is when it last reached the administrator.
	sent time.Time
}

// Notifier sends a record of a module and message when it recurs threshold
// times within window, or at once when it is urgent, at most once per
// quietPeriod.
type Notifier struct {
	queue  *Queue
	sender Sender
	coins  telegramhtml.Coins
	// logger must not forward to queue, or a failed delivery would be queued.
	logger *slog.Logger
	groups map[string]*group
	// unsent holds the messages whose delivery Run's cancellation aborted;
	// Flush sends them.
	unsent []string
}

func New(queue *Queue, sender Sender, coins telegramhtml.Coins, logger *slog.Logger) (*Notifier, error) {
	if queue == nil || sender == nil || logger == nil {
		return nil, fmt.Errorf("invalid operations notifier")
	}
	return &Notifier{queue: queue, sender: sender, coins: coins, logger: logger.With("module", "ops_notify"), groups: map[string]*group{}}, nil
}

func (n *Notifier) Run(ctx context.Context) error {
	ticker := time.NewTicker(cleanPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case record := <-n.queue.records:
			if text, ok := n.receive(record); ok {
				n.send(ctx, text)
			}
		case now := <-ticker.C:
			n.forget(now)
			n.logDropped(ctx)
		}
	}
}

// Flush sends, for the shutdown of the process, the messages whose delivery
// Run's cancellation aborted, the records still queued that reach threshold,
// and the latest record of every group that recurred within window but has
// not reached it, so the failure that stops the process is delivered. Call it
// only after Run returned.
func (n *Notifier) Flush(ctx context.Context) {
	texts := n.unsent
	n.unsent = nil
	for drained := false; !drained; {
		select {
		case record := <-n.queue.records:
			if text, ok := n.receive(record); ok {
				texts = append(texts, text)
			}
		default:
			drained = true
		}
	}
	now := time.Now()
	for _, key := range slices.Sorted(maps.Keys(n.groups)) {
		current := n.groups[key]
		if len(current.recent) > 0 && now.Sub(current.recent[len(current.recent)-1]) < window {
			texts = append(texts, format(n.coins, current.latest))
		}
	}
	for _, text := range texts {
		n.send(ctx, text)
	}
	n.logDropped(ctx)
}

// receive counts record and returns its message when its group reached
// threshold within window, or record is urgent, and was not sent within
// quietPeriod.
func (n *Notifier) receive(record slog.Record) (string, bool) {
	key := module(record) + "\x00" + record.Message
	at := record.Time
	current, ok := n.groups[key]
	if !ok {
		current = &group{}
		n.groups[key] = current
	}
	if !current.sent.IsZero() && at.Sub(current.sent) < quietPeriod {
		return "", false
	}
	current.recent = slices.DeleteFunc(current.recent, func(earlier time.Time) bool { return at.Sub(earlier) >= window })
	current.recent = append(current.recent, at)
	current.latest = record
	if len(current.recent) < threshold && !urgent(record) {
		return "", false
	}
	current.sent, current.recent = at, nil
	return format(n.coins, record), true
}

// forget drops the groups that neither recurred within window nor were sent
// within quietPeriod before now.
func (n *Notifier) forget(now time.Time) {
	maps.DeleteFunc(n.groups, func(_ string, current *group) bool {
		return now.Sub(current.sent) >= quietPeriod && (len(current.recent) == 0 || now.Sub(current.recent[len(current.recent)-1]) >= window)
	})
}

// logDropped logs, without notifying, the records the full queue dropped.
func (n *Notifier) logDropped(ctx context.Context) {
	if dropped := n.queue.dropped.Swap(0); dropped > 0 {
		n.logger.InfoContext(ctx, "log records were dropped because the notification queue was full", "dropped", dropped)
	}
}

// send delivers text; a delivery that ctx's cancellation aborts is kept for
// Flush, so stopping Run never loses the message it was sending.
func (n *Notifier) send(ctx context.Context, text string) {
	err := n.sender.SendAdministratorMessage(ctx, text)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		n.unsent = append(n.unsent, text)
	default:
		n.logger.WarnContext(ctx, "administrator notification failed", "error", err)
	}
}

// urgent reports a record marked logging.Urgent.
func urgent(record slog.Record) bool {
	result := false
	record.Attrs(func(attr slog.Attr) bool {
		result = attr.Equal(logging.Urgent)
		return !result
	})
	return result
}

func module(record slog.Record) string {
	result := ""
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "module" {
			result = attr.Value.String()
			return false
		}
		return true
	})
	return result
}

// format writes record as Telegram HTML: a bold title with the level and
// module, the message, and a line per attribute, its value monospaced or, for
// a symbol, linked to the coin. The message and values are joined into one
// line each and capped, so a message too long for Telegram ends at a whole
// line and keeps the message and the first attributes.
func format(coins telegramhtml.Coins, record slog.Record) string {
	icon := "⚠️"
	if record.Level >= slog.LevelError {
		icon = "🛑"
	}
	title := icon + " " + record.Level.String()
	if name := module(record); name != "" {
		title += " · " + name
	}
	lines := []string{telegramhtml.Title(title), line(record.Message)}
	record.Attrs(func(attr slog.Attr) bool {
		switch attr.Key {
		case "module": // in the title
		case logging.Urgent.Key: // for the notifier only
		case "symbol":
			lines = append(lines, "symbol: "+coins.Symbol(attr.Value.String()))
		default:
			lines = append(lines, line(attr.Key)+": <code>"+line(attr.Value.String())+"</code>")
		}
		return true
	})
	return telegramhtml.Truncate(strings.Join(lines, "\n"), "\n…")
}

// line escapes text, joins its lines, and caps it at maxLineLength bytes,
// cutting neither a character nor an HTML entity.
func line(text string) string {
	escaped := telegramhtml.OneLine(text)
	if len(escaped) <= maxLineLength {
		return escaped
	}
	cut := escaped[:maxLineLength-len("…")]
	if entity := strings.LastIndexByte(cut, '&'); entity >= 0 && !strings.Contains(cut[entity:], ";") {
		cut = cut[:entity]
	}
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "…"
}
