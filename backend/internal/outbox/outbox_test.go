package outbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// A recipient gets the messages in order once Telegram answers again, those
// left from before the start included, and meanwhile delays nobody else.
func TestDeliveryOutlivesAnOutageOfOneRecipient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, sender := &memoryStore{}, &recordingSender{fail: map[int64]error{1: errors.New("bad gateway")}}
		store.add(1, "a", time.Now())
		store.add(1, "b", time.Now())
		service := run(t, store, sender, slog.New(slog.DiscardHandler))
		synctest.Wait()
		store.add(2, "c", time.Now())
		store.add(1, "d", time.Now())
		service.Wake()
		synctest.Wait()
		if got := sender.delivered(); !slices.Equal(got, []string{"2:c"}) {
			t.Fatalf("delivered %q during the outage, want only 2:c", got)
		}
		sender.setFailure(1, nil)
		time.Sleep(maxRetryDelay)
		synctest.Wait()
		if got := sender.delivered(); !slices.Equal(got, []string{"2:c", "1:a", "1:b", "1:d"}) || store.count() != 0 {
			t.Fatalf("delivered %q, %d messages left", got, store.count())
		}
	})
}

// A message that Telegram rejects or that is too old is dropped with an
// error, and the next ones go on.
func TestUndeliverableMessagesAreDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		store, sender := &memoryStore{}, &recordingSender{fail: map[int64]error{1: fmt.Errorf("%w: blocked", ErrRejected)}}
		store.add(1, "rejected", time.Now())
		store.add(2, "old", time.Now().Add(-maxAge-time.Second))
		store.add(2, "new", time.Now().Add(-maxAge+time.Second))
		run(t, store, sender, slog.New(slog.NewTextHandler(&logs, nil)))
		synctest.Wait()
		if got := sender.delivered(); !slices.Equal(got, []string{"2:new"}) || store.count() != 0 {
			t.Fatalf("delivered %q, %d messages left", got, store.count())
		}
		if output := logs.String(); strings.Count(output, "level=ERROR") != 2 {
			t.Fatalf("logged %q, want an error per dropped message", output)
		}
	})
}

// A message whose deletion fails is not sent again.
func TestFailedDeletionDoesNotRepeatTheMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, sender := &memoryStore{failedDeletions: 3}, &recordingSender{}
		store.add(1, "a", time.Now())
		run(t, store, sender, slog.New(slog.DiscardHandler))
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := sender.delivered(); !slices.Equal(got, []string{"1:a"}) || store.count() != 0 {
			t.Fatalf("delivered %q, %d messages left", got, store.count())
		}
	})
}

// A stop while a message is being sent still lets its deletion finish, so the
// next start does not repeat it, and sends no further message.
func TestStopFinishesTheMessageBeingSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, sender := &memoryStore{}, &recordingSender{}
		store.add(1, "a", time.Now())
		store.add(1, "b", time.Now())
		ctx, stop := context.WithCancel(t.Context())
		sender.onSend = stop
		if err := New(store, sender, slog.New(slog.DiscardHandler)).Run(ctx); err != nil {
			t.Fatal(err)
		}
		if got := sender.delivered(); !slices.Equal(got, []string{"1:a"}) || store.count() != 1 {
			t.Fatalf("delivered %q with %d messages left, want 1:a and one left", got, store.count())
		}
	})
}

// run runs a service until the test ends.
func run(t *testing.T, store Store, sender Sender, logger *slog.Logger) *Service {
	service := New(store, sender, logger)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- service.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return service
}

type memoryStore struct {
	mu       sync.Mutex
	lastID   int64
	messages []Message
	// failedDeletions is how many deletions still fail.
	failedDeletions int
}

func (store *memoryStore) add(telegramID int64, text string, at time.Time) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.lastID++
	store.messages = append(store.messages, Message{ID: store.lastID, TelegramID: telegramID, Text: text, CreatedAt: at})
}

func (store *memoryStore) count() int {
	store.mu.Lock()
	defer store.mu.Unlock()
	return len(store.messages)
}

func (store *memoryStore) ListMessageRecipients(context.Context) ([]int64, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	var recipients []int64
	for _, message := range store.messages {
		if !slices.Contains(recipients, message.TelegramID) {
			recipients = append(recipients, message.TelegramID)
		}
	}
	return recipients, nil
}

func (store *memoryStore) NextMessage(_ context.Context, telegramID int64) (Message, bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	index := slices.IndexFunc(store.messages, func(message Message) bool { return message.TelegramID == telegramID })
	if index < 0 {
		return Message{}, false, nil
	}
	return store.messages[index], true, nil
}

func (store *memoryStore) DeleteMessage(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.failedDeletions > 0 {
		store.failedDeletions--
		return errors.New("database unavailable")
	}
	store.messages = slices.DeleteFunc(store.messages, func(message Message) bool { return message.ID == id })
	return nil
}

// recordingSender records the messages it delivers and fails those to the
// recipients in fail.
type recordingSender struct {
	mu   sync.Mutex
	fail map[int64]error
	sent []string
	// onSend, when set, runs during every delivery.
	onSend func()
}

func (sender *recordingSender) Send(_ context.Context, telegramID int64, text string) error {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	if err := sender.fail[telegramID]; err != nil {
		return err
	}
	if sender.onSend != nil {
		sender.onSend()
	}
	sender.sent = append(sender.sent, fmt.Sprintf("%d:%s", telegramID, text))
	return nil
}

func (sender *recordingSender) setFailure(telegramID int64, err error) {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	sender.fail[telegramID] = err
}

func (sender *recordingSender) delivered() []string {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	return slices.Clone(sender.sent)
}
