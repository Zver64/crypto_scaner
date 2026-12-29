// Package outbox delivers Telegram messages that are stored in the
// transaction of the event they announce, such as a fired price alert, so
// neither an unreachable Telegram nor a stopped process loses them.
//
// A message is deleted only after it was sent, and an ordinary stop lets both
// finish. A process that dies between the two, or whose send or deletion
// failed, without an answer or until the stop, sends it again: a message is
// delivered at least once and may repeat.
package outbox

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"crypto-scanner/internal/platform/backoff"
	"crypto-scanner/internal/platform/logging"
)

const (
	// maxAge is how long an undelivered message is worth sending.
	maxAge = 24 * time.Hour
	// retryDelay and maxRetryDelay space the retries of a failed operation.
	retryDelay    = 10 * time.Second
	maxRetryDelay = 5 * time.Minute
	// deleteTimeout bounds one attempt to delete a sent message, which a stop
	// does not interrupt.
	deleteTimeout = 2 * time.Second
)

// ErrRejected is the failure of a message that sending again cannot fix.
var ErrRejected = errors.New("message rejected")

// Message is one Telegram HTML message to one recipient. ID and CreatedAt are
// set once it is stored.
type Message struct {
	ID         int64
	TelegramID int64
	Text       string
	CreatedAt  time.Time
}

type Store interface {
	// ListMessageRecipients returns the Telegram IDs with stored messages.
	ListMessageRecipients(context.Context) ([]int64, error)
	// NextMessage returns the earliest stored message to the recipient and
	// reports false when there is none.
	NextMessage(ctx context.Context, telegramID int64) (Message, bool, error)
	DeleteMessage(ctx context.Context, id int64) error
}

// Sender sends one message and fails with ErrRejected when sending it again
// is pointless. A delivery it started finishes, within a bounded time, even
// when ctx ends.
type Sender interface {
	Send(ctx context.Context, telegramID int64, text string) error
}

// Service delivers the stored messages, those of one recipient in order and
// one at a time, independently of the other recipients.
type Service struct {
	store  Store
	sender Sender
	logger *slog.Logger
	wake   chan struct{}
	// failures logs the recovery of each failure.
	failures *logging.Failures[failureKey]
}

// failureKey names a recurring failure: an operation and the recipient it
// concerns, zero for none.
type failureKey struct {
	operation  string
	telegramID int64
}

func New(store Store, sender Sender, logger *slog.Logger) *Service {
	logger = logger.With("module", "outbox")
	return &Service{store: store, sender: sender, logger: logger, wake: make(chan struct{}, 1), failures: logging.NewFailures[failureKey](logger)}
}

// Wake delivers the messages stored since the last call. It never blocks.
func (service *Service) Wake() {
	select {
	case service.wake <- struct{}{}:
	default:
	}
}

// Run delivers the messages left from before and then, whenever Wake is
// called, the new ones, until ctx is cancelled. The messages it leaves are
// delivered by the next Run.
func (service *Service) Run(ctx context.Context) error {
	var deliveries sync.WaitGroup
	defer deliveries.Wait()
	finished := make(chan int64)
	// active are the recipients being delivered to; a true one may have got
	// messages its delivery missed while finishing.
	active := map[int64]bool{}
	start := func(telegramID int64) {
		active[telegramID] = false
		deliveries.Go(func() {
			service.deliver(ctx, telegramID)
			select {
			case finished <- telegramID:
			case <-ctx.Done():
			}
		})
	}
	service.Wake()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-service.wake:
			var recipients []int64
			if !service.retry(ctx, failureKey{operation: "list recipients"}, func() (err error) {
				recipients, err = service.store.ListMessageRecipients(ctx)
				return err
			}) {
				return nil
			}
			for _, telegramID := range recipients {
				if _, running := active[telegramID]; running {
					active[telegramID] = true
				} else {
					start(telegramID)
				}
			}
		case telegramID := <-finished:
			again := active[telegramID]
			delete(active, telegramID)
			if again {
				start(telegramID)
			}
		}
	}
}

// deliver sends the messages of one recipient until none is left or ctx ends.
func (service *Service) deliver(ctx context.Context, telegramID int64) {
	for ctx.Err() == nil {
		var message Message
		found := false
		if !service.retry(ctx, failureKey{"load message", telegramID}, func() (err error) {
			message, found, err = service.store.NextMessage(ctx, telegramID)
			return err
		}) || !found {
			return
		}
		sending := failureKey{"send message", telegramID}
		if !service.retry(ctx, sending, func() error { return service.send(ctx, sending, message) }) {
			return
		}
		// Retried apart from the send, so a failed deletion repeats nothing.
		if !service.retry(ctx, failureKey{"delete message", telegramID}, func() error { return service.delete(ctx, message.ID) }) {
			return
		}
	}
}

// send sends message. It gives up, without an error, on one that is too old
// or rejected.
func (service *Service) send(ctx context.Context, key failureKey, message Message) error {
	reason := errors.New("undelivered for too long")
	if time.Since(message.CreatedAt) <= maxAge {
		reason = service.sender.Send(ctx, message.TelegramID, message.Text)
		if !errors.Is(reason, ErrRejected) {
			return reason
		}
	}
	service.failures.Forget(key)
	service.logger.ErrorContext(ctx, "Telegram message dropped", "message_id", message.ID, "telegram_id", message.TelegramID, "created_at", message.CreatedAt, "error", reason)
	return nil
}

// delete deletes a sent message, also when ctx ends meanwhile.
func (service *Service) delete(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deleteTimeout)
	defer cancel()
	return service.store.DeleteMessage(ctx, id)
}

// retry runs operation, with growing delays, until it succeeds, and reports
// false when ctx ends first.
func (service *Service) retry(ctx context.Context, key failureKey, operation func() error) bool {
	attributes := []any{"operation", key.operation}
	if key.telegramID != 0 {
		attributes = append(attributes, "telegram_id", key.telegramID)
	}
	for failures := 0; ; failures++ {
		err := operation()
		if err == nil {
			service.failures.Recover(ctx, key, "Telegram message delivery recovered", attributes...)
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		service.failures.Error(ctx, key, "Telegram message delivery failed", append(attributes, "error", err)...)
		if backoff.Sleep(ctx, backoff.Exponential(retryDelay, maxRetryDelay, failures)) != nil {
			return false
		}
	}
}
