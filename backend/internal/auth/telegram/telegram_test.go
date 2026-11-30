package telegram_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/auth/telegram"
)

const botToken = "123456789:AAExampleBotTokenForDeterministicTests"

// now is ten minutes after the auth date of validValues.
var now = time.Date(2026, time.August, 5, 4, 10, 0, 0, time.UTC)

var validValues = url.Values{
	"auth_date": {"1785902400"},
	"query_id":  {"AAHdF6IQAAAAAN0XogcAAAAA"},
	"user":      {`{"id":424242,"first_name":"Alice","username":"alice"}`},
}

func TestVerify(t *testing.T) {
	valid := signed(validValues)
	tests := []struct {
		name       string
		initData   string
		wantUserID int64
	}{
		{name: "valid", initData: valid, wantUserID: 424242},
		{name: "tampered data", initData: strings.Replace(valid, "424242", "424243", 1)},
		{name: "missing hash", initData: validValues.Encode()},
		{name: "repeated key", initData: valid + "&query_id=other"},
		{name: "missing user", initData: signed(without(validValues, "user"))},
		{name: "malformed user", initData: signed(replacing(validValues, "user", "not-json"))},
		{name: "missing auth date", initData: signed(without(validValues, "auth_date"))},
		{name: "malformed auth date", initData: signed(replacing(validValues, "auth_date", "yesterday"))},
		{name: "expired auth date", initData: signed(replacing(validValues, "auth_date", "1785902399"))},
		{name: "future auth date", initData: signed(replacing(validValues, "auth_date", "1785903031"))},
	}
	verifier := telegram.New(botToken, 10*time.Minute, telegram.Options{Now: func() time.Time { return now }})
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			userID, err := verifier.Verify(test.initData)
			if test.wantUserID != 0 {
				if err != nil || userID != test.wantUserID {
					t.Fatalf("Verify() = %d, %v; want %d", userID, err, test.wantUserID)
				}
				return
			}
			if !errors.Is(err, auth.ErrUnauthenticated) {
				t.Fatalf("Verify() = %d, %v; want ErrUnauthenticated", userID, err)
			}
		})
	}
}

// signed returns values signed for botToken as Telegram signs init data.
func signed(values url.Values) string {
	keys := slices.Sorted(maps.Keys(values))
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = key + "=" + values.Get(key)
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	_, _ = secret.Write([]byte(botToken))
	signature := hmac.New(sha256.New, secret.Sum(nil))
	_, _ = signature.Write([]byte(strings.Join(parts, "\n")))
	return replacing(values, "hash", hex.EncodeToString(signature.Sum(nil))).Encode()
}

func replacing(values url.Values, key, value string) url.Values {
	result := clone(values)
	result.Set(key, value)
	return result
}

func without(values url.Values, key string) url.Values {
	result := clone(values)
	result.Del(key)
	return result
}

func clone(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, items := range values {
		result[key] = slices.Clone(items)
	}
	return result
}
