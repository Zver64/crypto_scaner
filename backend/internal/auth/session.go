package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"crypto-scanner/internal/platform/backoff"
	"crypto-scanner/internal/platform/logging"
)

const (
	tokenBytes = 32
	// extendAfter is how much lifetime a session must have used before a
	// request moves its expiry, so most requests write nothing.
	extendAfter  = time.Minute
	prunePeriod  = time.Hour
	pruneTimeout = 30 * time.Second
)

// ErrSessionNotFound means that no stored session matches a token.
var ErrSessionNotFound = errors.New("session not found")

// InitDataVerifier verifies Telegram Mini App init data and returns the
// Telegram user ID it was issued for. It fails with ErrUnauthenticated.
type InitDataVerifier interface {
	Verify(rawInitData string) (int64, error)
}

// SessionKind is how a session was signed in. A user has at most one session
// of each kind, so signing in one way never ends the session of the other.
type SessionKind string

const (
	// SessionTelegram is a session of the Mini App, issued for init data.
	SessionTelegram SessionKind = "telegram"
	// SessionBrowser is a session of a browser signed in with Telegram.
	SessionBrowser SessionKind = "browser"
)

// Session is a stored session with its user.
type Session struct {
	User      User
	ExpiresAt time.Time
}

// NewSession is a session to store under the SHA-256 of its token.
type NewSession struct {
	TokenHash []byte
	UserID    int64
	Kind      SessionKind
	CreatedAt time.Time
	ExpiresAt time.Time
}

// SessionStore persists sessions by token hash and finds the users that
// sessions are issued for.
type SessionStore interface {
	UserStore
	// CreateSession stores a session in place of its user's earlier sessions
	// of the same kind.
	CreateSession(context.Context, NewSession) error
	// FindSession fails with ErrSessionNotFound.
	FindSession(ctx context.Context, tokenHash []byte) (Session, error)
	// ExtendSession moves the expiry to expiresAt only if that extends it by
	// at least minimumExtension.
	ExtendSession(ctx context.Context, tokenHash []byte, expiresAt time.Time, minimumExtension time.Duration) error
	DeleteSession(ctx context.Context, tokenHash []byte) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)
}

// IssuedSession is a new session token. The token is returned only once.
type IssuedSession struct {
	Token     string
	ExpiresAt time.Time
}

// SessionOptions exposes the clock used for session lifetimes.
type SessionOptions struct {
	Now func() time.Time
}

// Sessions issues opaque session tokens for verified Telegram users, from Mini
// App init data or a browser sign-in, and finds the users of those tokens.
// Tokens expire after ttl without use; each use moves the expiry.
type Sessions struct {
	store    SessionStore
	verifier InitDataVerifier
	ttl      time.Duration
	logger   *slog.Logger
	now      func() time.Time
}

// NewSessions creates the session service; zero options use the system clock.
func NewSessions(store SessionStore, verifier InitDataVerifier, ttl time.Duration, logger *slog.Logger, options SessionOptions) *Sessions {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &Sessions{store: store, verifier: verifier, ttl: ttl, logger: logger.With("module", "auth"), now: now}
}

// Exchange verifies init data and issues a Mini App session for its
// application user, which replaces the previous one.
// It fails with ErrUnauthenticated or ErrAccessDenied.
func (sessions *Sessions) Exchange(ctx context.Context, rawInitData string) (IssuedSession, error) {
	telegramID, err := sessions.verifier.Verify(rawInitData)
	if err != nil {
		return IssuedSession{}, err
	}
	return sessions.issue(ctx, telegramID, SessionTelegram)
}

// IssueBrowser issues a browser session for the application user of a verified
// Telegram ID, which replaces the previous one. It fails with ErrAccessDenied
// when no application user has that ID.
func (sessions *Sessions) IssueBrowser(ctx context.Context, telegramID int64) (IssuedSession, error) {
	return sessions.issue(ctx, telegramID, SessionBrowser)
}

func (sessions *Sessions) issue(ctx context.Context, telegramID int64, kind SessionKind) (IssuedSession, error) {
	user, err := sessions.store.FindByTelegramID(ctx, telegramID)
	if errors.Is(err, ErrUserNotFound) {
		return IssuedSession{}, ErrAccessDenied
	}
	if err != nil {
		return IssuedSession{}, err
	}
	raw := make([]byte, tokenBytes)
	_, _ = rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := sessions.now()
	expiresAt := now.Add(sessions.ttl)
	if err := sessions.store.CreateSession(ctx, NewSession{TokenHash: hashToken(token), UserID: user.ID, Kind: kind, CreatedAt: now, ExpiresAt: expiresAt}); err != nil {
		return IssuedSession{}, fmt.Errorf("create session: %w", err)
	}
	return IssuedSession{Token: token, ExpiresAt: expiresAt}, nil
}

// authenticate returns the user of a live session, with the session's expiry,
// and extends that expiry. It fails with ErrUnauthenticated, also once the
// user is deleted.
func (sessions *Sessions) authenticate(ctx context.Context, token string) (User, error) {
	if !wellFormedToken(token) {
		return User{}, ErrUnauthenticated
	}
	tokenHash := hashToken(token)
	session, err := sessions.store.FindSession(ctx, tokenHash)
	if errors.Is(err, ErrSessionNotFound) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, fmt.Errorf("find session: %w", err)
	}
	now := sessions.now()
	if !now.Before(session.ExpiresAt) {
		return User{}, ErrUnauthenticated
	}
	user := session.User
	user.SessionExpiresAt = session.ExpiresAt
	if extended := now.Add(sessions.ttl); extended.Sub(session.ExpiresAt) >= extendAfter {
		if err := sessions.store.ExtendSession(ctx, tokenHash, extended, extendAfter); err != nil {
			return User{}, fmt.Errorf("extend session: %w", err)
		}
		user.SessionExpiresAt = extended
	}
	return user, nil
}

// Revoke deletes the session of a token; unknown tokens are ignored.
func (sessions *Sessions) Revoke(ctx context.Context, token string) error {
	if !wellFormedToken(token) {
		return nil
	}
	if err := sessions.store.DeleteSession(ctx, hashToken(token)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// Run deletes expired sessions hourly until ctx is cancelled.
func (sessions *Sessions) Run(ctx context.Context) error {
	// pruneFailure logs the recovery of pruning after a failure.
	pruneFailure := logging.NewFailure(sessions.logger)
	for {
		if backoff.Sleep(ctx, prunePeriod) != nil {
			return nil
		}
		pruneCtx, cancel := context.WithTimeout(ctx, pruneTimeout)
		deleted, err := sessions.store.DeleteExpiredSessions(pruneCtx, sessions.now())
		cancel()
		switch {
		case ctx.Err() != nil:
			return nil
		case err != nil:
			pruneFailure.Warn(ctx, "expired session pruning failed", "operation", "prune_sessions", "outcome", "failure", "error", err)
		default:
			pruneFailure.Recover(ctx, "expired session pruning recovered", "operation", "prune_sessions")
			if deleted > 0 {
				sessions.logger.InfoContext(ctx, "expired sessions pruned", "operation", "prune_sessions", "outcome", "success", "deleted", deleted)
			}
		}
	}
}

func wellFormedToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == tokenBytes
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
