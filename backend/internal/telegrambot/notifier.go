package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/platform/backoff"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"golang.org/x/time/rate"
)

// sendTimeout bounds the recipient lookup and the Telegram API call of a
// notification. Rate-limit waits, the bot-wide limiter's and Telegram's
// retry_after, are not bounded, so a burst is delayed, never dropped.
const sendTimeout = 10 * time.Second

// sendRetries is how often a notification is sent again after transient
// failures, waiting sendRetryBase before the first retry and twice as long
// before each next one, about half a minute in all.
const (
	sendRetries   = 5
	sendRetryBase = time.Second
)

var errNoAccess = errors.New("recipient no longer has access")

// Notifier sends notifications, written in Telegram HTML, within the bot-wide
// rate limit, and retries them after transient failures.
type Notifier struct {
	bot             *telegram.Bot
	users           auth.UserStore
	administratorID int64
	limiter         *rate.Limiter
}

func newNotifier(bot *telegram.Bot, users auth.UserStore, administratorID int64) *Notifier {
	return &Notifier{bot: bot, users: users, administratorID: administratorID, limiter: rate.NewLimiter(rate.Limit(25), 25)}
}

// Send delivers text to a user, such as a price or strategy alert. It
// rechecks the recipient's access immediately before sending.
func (notifier *Notifier) Send(ctx context.Context, telegramID int64, text string) error {
	return notifier.notify(ctx, telegramID, text, true)
}

// SendAdministratorMessage sends an operational message to the configured
// administrator. The administrator is configured, so access is not
// rechecked.
func (notifier *Notifier) SendAdministratorMessage(ctx context.Context, text string) error {
	return notifier.notify(ctx, notifier.administratorID, text, false)
}

// notification builds the parameters of text, written in Telegram HTML,
// without previews of its links. Every notification goes so; the bot's own
// dialog stays plain.
func notification(chatID int64, text string) *telegram.SendMessageParams {
	disabled := true
	return &telegram.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: &disabled}}
}

// notify sends text to chatID, and again after transient failures: a Telegram
// 429 after its retry_after, others after a growing delay. A send that failed
// without an answer may have arrived, so a retry may repeat the message.
func (notifier *Notifier) notify(ctx context.Context, chatID int64, text string, recheckAccess bool) error {
	for attempt := 0; ; attempt++ {
		err := notifier.send(ctx, chatID, text, recheckAccess)
		if err == nil || attempt == sendRetries || rejected(err) {
			return err
		}
		delay := backoff.Exponential(sendRetryBase, time.Minute, attempt)
		if tooMany, ok := errors.AsType[*telegram.TooManyRequestsError](err); ok {
			delay = time.Duration(tooMany.RetryAfter) * time.Second
		}
		if backoff.Sleep(ctx, delay) != nil {
			return err
		}
	}
}

// rejected reports a failure that sending again cannot fix.
func rejected(err error) bool {
	return slices.ContainsFunc([]error{errNoAccess, telegram.ErrorForbidden, telegram.ErrorBadRequest, telegram.ErrorUnauthorized, telegram.ErrorNotFound},
		func(target error) bool { return errors.Is(err, target) })
}

// send waits for the bot-wide rate limit with the caller's context, so only
// its cancellation ends the wait, and then sends text, rechecking the
// recipient's access first when asked.
func (notifier *Notifier) send(ctx context.Context, chatID int64, text string, recheckAccess bool) error {
	if err := notifier.limiter.Wait(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if recheckAccess {
		if _, err := notifier.users.FindByTelegramID(ctx, chatID); errors.Is(err, auth.ErrUserNotFound) {
			return errNoAccess
		} else if err != nil {
			return fmt.Errorf("look up recipient: %w", err)
		}
	}
	_, err := notifier.bot.SendMessage(ctx, notification(chatID, text))
	return err
}
