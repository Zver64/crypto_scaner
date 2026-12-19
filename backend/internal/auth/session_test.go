package auth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type sessionStoreFake struct {
	SessionStore
	session  Session
	extended time.Time
}

func (store *sessionStoreFake) FindSession(context.Context, []byte) (Session, error) {
	return store.session, nil
}

func (store *sessionStoreFake) ExtendSession(_ context.Context, _ []byte, expiresAt time.Time, _ time.Duration) error {
	store.extended = expiresAt
	return nil
}

// Sessions expire after the lifetime without use, and use moves the expiry
// forward, which the user reports.
func TestSessionsAuthenticateExpiry(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		expires      time.Time
		wantErr      error
		wantExtended time.Time
		wantExpires  time.Time
	}{
		{name: "expired", expires: now, wantErr: ErrUnauthenticated},
		{name: "extends expiry", expires: now.Add(10 * time.Minute), wantExtended: now.Add(time.Hour), wantExpires: now.Add(time.Hour)},
		{name: "recent extension skipped", expires: now.Add(time.Hour - extendAfter/2), wantExpires: now.Add(time.Hour - extendAfter/2)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &sessionStoreFake{session: Session{User: User{ID: 1}, ExpiresAt: test.expires}}
			sessions := NewSessions(store, nil, time.Hour, slog.New(slog.DiscardHandler), SessionOptions{Now: func() time.Time { return now }})
			user, err := sessions.authenticate(t.Context(), strings.Repeat("A", 43))
			if !errors.Is(err, test.wantErr) || !store.extended.Equal(test.wantExtended) || !user.SessionExpiresAt.Equal(test.wantExpires) {
				t.Fatalf("Authenticate() error = %v, extended to %v, user expiry %v; want %v, %v, %v", err, store.extended, user.SessionExpiresAt, test.wantErr, test.wantExtended, test.wantExpires)
			}
		})
	}
}
