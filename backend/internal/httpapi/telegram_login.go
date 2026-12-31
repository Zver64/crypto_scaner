package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"crypto-scanner/internal/auth"
)

// TelegramCallbackPath is where Telegram redirects a browser sign-in back to.
const TelegramCallbackPath = "/api/v1/auth/telegram/callback"

const (
	// sessionCookie carries the session of a browser signed in with Telegram.
	sessionCookie = "__Host-session"
	// loginCookie keeps the challenge of a browser sign-in until Telegram
	// redirects back.
	loginCookie         = "__Host-telegram-login"
	loginCookieLifetime = 10 * time.Minute
	// accessDeniedLocation tells the application that the Telegram user has
	// no access.
	accessDeniedLocation = "/?auth_error=access_denied"
)

// TelegramLogin signs browsers in with Telegram OpenID Connect. Begin returns
// the Telegram authorization address and the challenge the browser keeps;
// Finish exchanges the code of a sign-in whose state matched the challenge
// for the verified Telegram user ID. Finish fails with auth.ErrUnauthenticated
// when Telegram rejects the sign-in.
type TelegramLogin interface {
	Begin() (string, auth.LoginChallenge)
	Finish(ctx context.Context, code string, challenge auth.LoginChallenge) (int64, error)
}

func (api *api) StartTelegramLogin(_ context.Context, _ StartTelegramLoginRequestObject) (StartTelegramLoginResponseObject, error) {
	address, challenge := api.TelegramLogin.Begin()
	cookie := hostCookie(loginCookie, encodeLoginChallenge(challenge))
	cookie.MaxAge = int(loginCookieLifetime / time.Second)
	value := cookie.String()
	return StartTelegramLogin302Response{Headers: StartTelegramLogin302ResponseHeaders{Location: &address, SetCookie: &value}}, nil
}

// FinishTelegramLogin always removes the sign-in cookie and redirects to the
// application; only a completed sign-in of an application user sets the
// session cookie.
func (api *api) FinishTelegramLogin(ctx context.Context, request FinishTelegramLoginRequestObject) (FinishTelegramLoginResponseObject, error) {
	redirect := loginRedirect{location: "/", cookies: []*http.Cookie{expiredCookie(loginCookie)}}
	challenge, ok := decodeLoginChallenge(stringValue(request.Params.UnderscoreUnderscoreHostTelegramLogin))
	if !ok {
		api.logTelegramLogin(ctx, slog.LevelInfo, "Telegram sign-in has no challenge, it expired or was not started here", nil)
		return redirect, nil
	}
	if subtle.ConstantTimeCompare([]byte(stringValue(request.Params.State)), []byte(challenge.State)) != 1 {
		api.logTelegramLogin(ctx, slog.LevelInfo, "Telegram sign-in state does not match its challenge", nil)
		return redirect, nil
	}
	code := stringValue(request.Params.Code)
	if code == "" {
		api.logTelegramLogin(ctx, slog.LevelInfo, "Telegram sign-in returned no authorization code", nil)
		return redirect, nil
	}
	telegramID, err := api.TelegramLogin.Finish(ctx, code, challenge)
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		api.logTelegramLogin(ctx, slog.LevelInfo, "Telegram rejected the sign-in", err)
		return redirect, nil
	case err != nil:
		api.logTelegramLogin(ctx, slog.LevelWarn, "Telegram sign-in failed", err)
		return redirect, nil
	}
	issued, err := api.Sessions.IssueBrowser(ctx, telegramID)
	switch {
	case errors.Is(err, auth.ErrAccessDenied):
		api.logTelegramLogin(ctx, slog.LevelInfo, "Telegram user without access tried to sign in", nil, "telegram_id", telegramID)
		redirect.location = accessDeniedLocation
		return redirect, nil
	case err != nil:
		api.logTelegramLogin(ctx, slog.LevelError, "session for Telegram sign-in not issued", err)
		return redirect, nil
	}
	redirect.cookies = append(redirect.cookies, sessionCookieUntil(issued.Token, issued.ExpiresAt))
	return redirect, nil
}

// logTelegramLogin logs why a sign-in ended without a session; a failure the
// client caused by leaving is logged at INFO whatever its level.
func (api *api) logTelegramLogin(ctx context.Context, level slog.Level, message string, err error, attributes ...any) {
	attributes = append(append([]any{"module", "httpapi", "operation", "telegram_login"}, requestAttributes(ctx)...), attributes...)
	if err != nil {
		attributes = append(attributes, "error", err)
		if clientGone(ctx, err) {
			level = slog.LevelInfo
		}
	}
	api.logger.Log(ctx, level, message, attributes...)
}

// loginRedirect answers the Telegram callback with a redirect that sets
// several cookies, which the generated response, with one Set-Cookie header,
// cannot.
type loginRedirect struct {
	location string
	cookies  []*http.Cookie
}

func (redirect loginRedirect) VisitFinishTelegramLoginResponse(response http.ResponseWriter) error {
	for _, cookie := range redirect.cookies {
		http.SetCookie(response, cookie)
	}
	response.Header().Set("Location", redirect.location)
	response.WriteHeader(http.StatusFound)
	return nil
}

// hostCookie is a cookie with the __Host- prefix requirements: Secure, Path=/,
// and no Domain; it is never readable by scripts nor sent by cross-site
// subrequests.
func hostCookie(name, value string) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// sessionCookieUntil carries a session token until the session expires.
func sessionCookieUntil(token string, expiresAt time.Time) *http.Cookie {
	cookie := hostCookie(sessionCookie, token)
	cookie.Expires = expiresAt
	return cookie
}

// expiredCookie removes a hostCookie.
func expiredCookie(name string) *http.Cookie {
	cookie := hostCookie(name, "")
	cookie.MaxAge = -1
	return cookie
}

// encodeLoginChallenge joins the base64url parts of a challenge with dots,
// which base64url never contains.
func encodeLoginChallenge(challenge auth.LoginChallenge) string {
	return challenge.State + "." + challenge.Nonce + "." + challenge.Verifier
}

func decodeLoginChallenge(raw string) (auth.LoginChallenge, bool) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return auth.LoginChallenge{}, false
	}
	return auth.LoginChallenge{State: parts[0], Nonce: parts[1], Verifier: parts[2]}, true
}

func stringValue(pointer *string) string {
	if pointer == nil {
		return ""
	}
	return *pointer
}
