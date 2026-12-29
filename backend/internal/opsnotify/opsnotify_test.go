package opsnotify

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"crypto-scanner/internal/platform/logging"
	"crypto-scanner/internal/telegramhtml"
)

// Long multi-line texts are joined into one line each and capped, so the
// administrator gets the message and its attributes within Telegram's limit,
// without a cut tag or entity.
func TestFormatCapsLongLines(t *testing.T) {
	record := slog.NewRecord(time.Now(), slog.LevelWarn, strings.Repeat("refresh\nfailed ", 400), 0)
	record.AddAttrs(slog.String("module", "coin_metadata"), slog.String("error", "upstream status 502:"+strings.Repeat("<html>\nbad gateway\n", 400)))
	got := format(telegramhtml.Coins{}, record)
	lines := strings.Split(got, "\n")
	if len(got) > telegramhtml.MaxLength || len(lines) != 3 || lines[0] != "<b>⚠️ WARN · coin_metadata</b>" ||
		!strings.HasPrefix(lines[1], "refresh failed refresh") || !strings.HasSuffix(lines[1], "…") ||
		!strings.HasPrefix(lines[2], "error: <code>upstream status 502:&lt;html&gt;") || !strings.HasSuffix(lines[2], "bad gateway …</code>") {
		t.Fatalf("format() = %q", got)
	}
}

// A record reaches the administrator only when its module and message recur
// threshold times within window, and then not again within quietPeriod.
func TestRecordsSentWhenRecurring(t *testing.T) {
	notifier, err := New(NewQueue(), &recordingSender{}, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var sent []time.Duration
	for _, offset := range []time.Duration{
		0, 4 * time.Minute, 9 * time.Minute, 10 * time.Minute, // never three within the window
		11 * time.Minute,                                     // the third within the window
		12 * time.Minute, 13 * time.Minute, 14 * time.Minute, // silent after a delivery
		72 * time.Minute, 73 * time.Minute, 74 * time.Minute, // recurring again an hour later
	} {
		if _, ok := notifier.receive(slog.NewRecord(start.Add(offset), slog.LevelError, "client failed", 0)); ok {
			sent = append(sent, offset)
		}
	}
	if want := []time.Duration{11 * time.Minute, 74 * time.Minute}; !slices.Equal(sent, want) {
		t.Fatalf("sent at %v, want %v", sent, want)
	}
}

// An urgent record is sent at its first occurrence, without the mark, and then
// not again within quietPeriod.
func TestUrgentRecordsAreSentAtOnce(t *testing.T) {
	queue := NewQueue()
	notifier, err := New(queue, &recordingSender{}, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	logger := logging.New(io.Discard, "info", logging.Options{Forward: queue.Forward}).With("module", "binance_exchange")
	var texts []string
	for range 2 {
		logger.Error("banned", "status", 418, logging.Urgent)
		if text, ok := notifier.receive(<-queue.records); ok {
			texts = append(texts, text)
		}
	}
	if want := []string{"<b>🛑 ERROR · binance_exchange</b>\nbanned\nstatus: <code>418</code>"}; !slices.Equal(texts, want) {
		t.Fatalf("sent %q, want %q", texts, want)
	}
}

// Shutdown sends the latest record of the failures that recurred within the
// window but not reached the threshold, such as the one stopping the process,
// and nothing more for those already sent.
func TestFlushSendsRecentRecordsBelowThreshold(t *testing.T) {
	queue := NewQueue()
	sender := &recordingSender{}
	notifier, err := New(queue, sender, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	for range threshold + 1 {
		queue.Forward(slog.NewRecord(time.Now(), slog.LevelError, "stream stopped", 0))
	}
	queue.Forward(slog.NewRecord(time.Now(), slog.LevelError, "application failed", 0))

	notifier.Flush(t.Context())

	if len(sender.texts) != 2 || !strings.Contains(sender.texts[0], "stream stopped") || !strings.Contains(sender.texts[1], "application failed") {
		t.Fatalf("sent %q, want the recurring record once and the failure", sender.texts)
	}
}

// A record whose delivery stopping Run aborts is delivered by Flush.
func TestFlushSendsRecordAbortedByStop(t *testing.T) {
	queue := NewQueue()
	sender := &blockingSender{started: make(chan struct{}, 1), block: true}
	notifier, err := New(queue, sender, telegramhtml.Coins{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = notifier.Run(ctx)
	}()
	for range threshold {
		queue.Forward(slog.NewRecord(time.Now(), slog.LevelError, "application failed", 0))
	}
	<-sender.started
	stop()
	<-done

	sender.block = false
	notifier.Flush(t.Context())

	if len(sender.texts) != 1 || !strings.Contains(sender.texts[0], "application failed") {
		t.Fatalf("sent %q, want the aborted record", sender.texts)
	}
}

// blockingSender blocks while block is set until ctx ends, failing the
// delivery, and records the deliveries made otherwise.
type blockingSender struct {
	recordingSender
	started chan struct{}
	block   bool
}

func (sender *blockingSender) SendAdministratorMessage(ctx context.Context, text string) error {
	if sender.block {
		sender.started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	return sender.recordingSender.SendAdministratorMessage(ctx, text)
}

type recordingSender struct{ texts []string }

func (sender *recordingSender) SendAdministratorMessage(_ context.Context, text string) error {
	sender.texts = append(sender.texts, text)
	return nil
}
