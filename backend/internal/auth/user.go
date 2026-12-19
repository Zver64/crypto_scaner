// Package auth contains application-facing authentication domain values.
package auth

import (
	"context"
	"errors"
	"time"
)

// ErrUserNotFound means that no application user matches an identity.
var ErrUserNotFound = errors.New("user not found")

var (
	// ErrUnauthenticated means that presented credentials are invalid or expired.
	ErrUnauthenticated = errors.New("credentials are invalid or expired")
	// ErrAccessDenied means that a valid identity is not an application user.
	ErrAccessDenied = errors.New("Telegram user is not allowed")
)

// User is an application user independent of its persistence representation.
type User struct {
	ID          int64
	TelegramID  int64
	Username    string
	DisplayName string
	// Administrator reports the scanner administrator, who manages global
	// settings such as the scanner indicators.
	Administrator bool
	// APIToken reports a user authenticated by an API token, a program,
	// rather than by a Telegram session.
	APIToken bool
	// SessionExpiresAt is when the session that authenticated the user ends
	// unless used again; zero for an API token.
	SessionExpiresAt time.Time
}

// UserStore is the persistence seam used by authentication.
type UserStore interface {
	FindByTelegramID(context.Context, int64) (User, error)
}

// LoginChallenge holds the secrets of one browser sign-in with Telegram
// OpenID Connect, which the browser keeps until Telegram redirects it back:
// State binds the redirect to the browser, Nonce the ID token to the sign-in,
// and Verifier is the PKCE code verifier.
type LoginChallenge struct {
	State    string
	Nonce    string
	Verifier string
}
