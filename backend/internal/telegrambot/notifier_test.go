package telegrambot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/outbox"

	telegram "github.com/go-telegram/bot"
)

type telegramResponses func(request *http.Request) (*http.Response, error)

func (respond telegramResponses) Do(request *http.Request) (*http.Response, error) {
	_, _ = io.Copy(io.Discard, request.Body)
	return respond(request)
}

// A notification outlives a short Telegram failure, but one Telegram rejects
// is not sent again.
func TestNotificationIsRetriedOnlyAfterTransientFailures(t *testing.T) {
	const (
		sent       = `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":100,"type":"private"}}}`
		badGateway = `{"ok":false,"error_code":502,"description":"Bad Gateway"}`
		blocked    = `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`
	)
	for _, test := range []struct {
		name string
		// responses are the bodies Telegram answers with, in order, the last
		// one repeatedly; an empty one is a network failure.
		responses []string
		requests  int
		fails     bool
	}{
		{name: "recovers", responses: []string{badGateway, "", sent}, requests: 3},
		{name: "stays unavailable", responses: []string{badGateway}, requests: 1 + sendRetries, fails: true},
		{name: "rejected", responses: []string{blocked}, requests: 1, fails: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				requests := 0
				client := telegramResponses(func(*http.Request) (*http.Response, error) {
					body := test.responses[min(requests, len(test.responses)-1)]
					requests++
					if body == "" {
						return nil, errors.New("connection reset")
					}
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})
				bot, err := telegram.New("123456:test-token", telegram.WithHTTPClient(time.Minute, client), telegram.WithSkipGetMe())
				if err != nil {
					t.Fatal(err)
				}
				err = newNotifier(bot, nil, 100).SendAdministratorMessage(t.Context(), "alert")
				if (err != nil) != test.fails || requests != test.requests {
					t.Fatalf("SendAdministratorMessage() = %v after %d requests, want failure %v after %d", err, requests, test.fails, test.requests)
				}
			})
		})
	}
}

// Only a message that can never arrive is rejected for good: one refused with
// the bot token arrives once the token is replaced.
func TestSendRejectsOnlyUndeliverableMessages(t *testing.T) {
	for body, want := range map[string]bool{
		`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`: true,
		`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`:            true,
		`{"ok":false,"error_code":401,"description":"Unauthorized"}`:                           false,
		`{"ok":false,"error_code":404,"description":"Not Found"}`:                              false,
	} {
		client := telegramResponses(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		bot, err := telegram.New("123456:test-token", telegram.WithHTTPClient(time.Minute, client), telegram.WithSkipGetMe())
		if err != nil {
			t.Fatal(err)
		}
		if err := newNotifier(bot, knownUsers{}, 100).Send(t.Context(), 200, "alert"); err == nil || errors.Is(err, outbox.ErrRejected) != want {
			t.Errorf("Send() = %v after %s, want rejected %v", err, body, want)
		}
	}
}

// A stop lets the request in flight finish, for a bounded time, but starts no
// retry; the operations notifier delivers its aborted messages itself.
func TestStopFinishesTheSendInFlight(t *testing.T) {
	for _, test := range []struct {
		name string
		// answer is how long Telegram takes to answer.
		answer time.Duration
		took   time.Duration
		fails  bool
	}{{"answers", 3 * time.Second, 3 * time.Second, false}, {"hangs", time.Hour, sendTimeout, true}} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithCancel(t.Context())
				requests := 0
				client := telegramResponses(func(request *http.Request) (*http.Response, error) {
					requests++
					stop()
					select {
					case <-time.After(test.answer):
						return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":200,"type":"private"}}}`))}, nil
					case <-request.Context().Done():
						return nil, request.Context().Err()
					}
				})
				bot, err := telegram.New("123456:test-token", telegram.WithHTTPClient(time.Minute, client), telegram.WithSkipGetMe())
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				err = newNotifier(bot, knownUsers{}, 100).Send(ctx, 200, "alert")
				if took := time.Since(start); (err != nil) != test.fails || took != test.took || requests != 1 {
					t.Fatalf("Send() = %v after %s and %d requests, want failure %v after %s and one", err, took, requests, test.fails, test.took)
				}
			})
		})
	}
}

// knownUsers knows every user.
type knownUsers struct{ auth.UserStore }

func (knownUsers) FindByTelegramID(_ context.Context, telegramID int64) (auth.User, error) {
	return auth.User{TelegramID: telegramID}, nil
}
