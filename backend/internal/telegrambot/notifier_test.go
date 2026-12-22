package telegrambot

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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
