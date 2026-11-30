package auth

import (
	"context"
	"strings"
)

// Authenticator finds the user of a request credential: a session token, or
// an API token (APITokenPrefix), and marks the scanner administrator.
type Authenticator struct {
	sessions        *Sessions
	apiTokens       *APITokens
	administratorID int64
}

// NewAuthenticator creates the authenticator. administratorID is the Telegram
// ID of the scanner administrator.
func NewAuthenticator(sessions *Sessions, apiTokens *APITokens, administratorID int64) *Authenticator {
	return &Authenticator{sessions: sessions, apiTokens: apiTokens, administratorID: administratorID}
}

// Authenticate returns the user of a live session, extending its idle expiry,
// or of an API token. It fails with ErrUnauthenticated, also once the user,
// the session, or the API token is deleted.
func (authenticator *Authenticator) Authenticate(ctx context.Context, token string) (User, error) {
	authenticate := authenticator.sessions.authenticate
	if strings.HasPrefix(token, APITokenPrefix) {
		authenticate = authenticator.apiTokens.authenticate
	}
	user, err := authenticate(ctx, token)
	if err != nil {
		return User{}, err
	}
	user.Administrator = user.TelegramID == authenticator.administratorID
	return user, nil
}
