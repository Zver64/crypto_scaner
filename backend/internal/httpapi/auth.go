package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"crypto-scanner/internal/auth"
)

// Sessions issues session tokens for Telegram init data or a Telegram ID
// verified by a browser sign-in, and revokes them. Exchange fails with
// auth.ErrUnauthenticated or auth.ErrAccessDenied, IssueBrowser with
// auth.ErrAccessDenied.
type Sessions interface {
	Exchange(ctx context.Context, rawInitData string) (auth.IssuedSession, error)
	IssueBrowser(ctx context.Context, telegramID int64) (auth.IssuedSession, error)
	Revoke(ctx context.Context, token string) error
}

// Authenticator finds the user of the session or API token of an HTTP or
// WebSocket request. It fails with auth.ErrUnauthenticated.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (auth.User, error)
}

type userContextKey struct{}

// credentialContextKey holds the presented credential.
type credentialContextKey struct{}

// credential is the init data of a session exchange, or the session token of
// an authenticated request, which cookie reports presented in sessionCookie.
type credential struct {
	value  string
	cookie bool
}

// UserFromContext returns the application user attached by the authentication middleware.
func UserFromContext(ctx context.Context) (auth.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(auth.User)
	return user, ok
}

func credentialFromContext(ctx context.Context) credential {
	presented, _ := ctx.Value(credentialContextKey{}).(credential)
	return presented
}

// Authentication failure messages shared by HTTP and WebSocket clients.
const (
	authenticationRequiredMessage = "Authentication is required"
	sessionInvalidMessage         = "Session is invalid or expired"
	initDataInvalidMessage        = "Telegram authentication is invalid or expired"
)

// requireSession protects handlers with "Authorization: Bearer <token>" or,
// for a request without an Authorization header, the session in
// sessionCookie. A request authenticated by the cookie that may change state
// (any method but GET, HEAD, and OPTIONS) must come from the same origin, and
// every request authenticated by it moves the cookie's expiry with the
// session's.
func requireSession(authenticator Authenticator, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
			presented, ok := sessionCredential(request)
			if !ok {
				writeAPIError(response, http.StatusUnauthorized, APIErrorCodeUnauthenticated, authenticationRequiredMessage, nil)
				return
			}
			if presented.cookie && !safeMethod(request.Method) && !sameOrigin(request) {
				writeAPIError(response, http.StatusForbidden, APIErrorCodeOriginMismatch, "The request must come from the origin of this service", nil)
				return
			}
			user, err := authenticator.Authenticate(request.Context(), presented.value)
			if err != nil {
				writeAuthenticationError(response, request, logger, err)
				return
			}
			if presented.cookie {
				http.SetCookie(response, sessionCookieUntil(presented.value, user.SessionExpiresAt))
			}
			ctx := context.WithValue(request.Context(), userContextKey{}, user)
			ctx = context.WithValue(ctx, credentialContextKey{}, presented)
			next.ServeHTTP(response, request.WithContext(ctx))
		})
	}
}

// sessionCredential returns the Bearer token of the Authorization header or,
// without that header, the session in sessionCookie.
func sessionCredential(request *http.Request) (credential, bool) {
	if header := request.Header.Get("Authorization"); header != "" {
		token, ok := authorizationCredential(header, "Bearer")
		return credential{value: token}, ok
	}
	return sessionCookieCredential(request)
}

// sessionCookieCredential returns the session in sessionCookie.
func sessionCookieCredential(request *http.Request) (credential, bool) {
	cookie, err := request.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return credential{}, false
	}
	return credential{value: cookie.Value, cookie: true}, true
}

// safeMethod reports a method that must not change state (RFC 9110).
func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// sameOrigin reports a request whose Origin header names the requested host.
func sameOrigin(request *http.Request) bool {
	raw := request.Header.Get("Origin")
	if raw == "" {
		return false
	}
	origin, err := url.Parse(raw)
	return err == nil && (origin.Scheme == "http" || origin.Scheme == "https") && strings.EqualFold(origin.Host, request.Host)
}

// writeAuthenticationError answers a request whose token Authenticator.Authenticate
// rejected: 401 for an invalid token, 500 for any other failure, which is
// logged.
func writeAuthenticationError(response http.ResponseWriter, request *http.Request, logger *slog.Logger, err error) {
	if errors.Is(err, auth.ErrUnauthenticated) {
		writeAPIError(response, http.StatusUnauthorized, APIErrorCodeUnauthenticated, sessionInvalidMessage, nil)
		return
	}
	attributes := append([]any{"module", "httpapi", "operation", "authenticate"}, requestAttributes(request.Context())...)
	attributes = append(attributes, "error", err)
	if clientGone(request.Context(), err) {
		logger.InfoContext(request.Context(), "session authentication canceled by the client", attributes...)
	} else {
		logger.ErrorContext(request.Context(), "session authentication failed", attributes...)
	}
	writeAPIError(response, http.StatusInternalServerError, APIErrorCodeInternalError, "Internal server error", nil)
}

// requireInitData passes "Authorization: tma <init data>" to the session
// exchange, which verifies it.
func requireInitData(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		initData, ok := authorizationCredential(request.Header.Get("Authorization"), "tma")
		if !ok {
			writeAPIError(response, http.StatusUnauthorized, APIErrorCodeUnauthenticated, authenticationRequiredMessage, nil)
			return
		}
		next.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), credentialContextKey{}, credential{value: initData})))
	})
}

// requireAdministrator rejects authenticated users other than the scanner
// administrator. It runs after requireSession.
func requireAdministrator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if user, ok := UserFromContext(request.Context()); !ok || !user.Administrator {
			writeAPIError(response, http.StatusForbidden, APIErrorCodeAdministratorRequired, "Only the scanner administrator can change scanner settings", nil)
			return
		}
		next.ServeHTTP(response, request)
	})
}

// refuseAPITokens answers 403 session_required, with message, to requests
// authenticated with an API token rather than a Mini App session. It runs
// after requireSession.
func refuseAPITokens(message string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
			if user, _ := UserFromContext(request.Context()); user.APIToken {
				writeAPIError(response, http.StatusForbidden, APIErrorCodeSessionRequired, message, nil)
				return
			}
			next.ServeHTTP(response, request)
		})
	}
}

// authorizationCredential returns the credential of an Authorization header
// with scheme, which matches case-insensitively (RFC 9110).
func authorizationCredential(header, scheme string) (string, bool) {
	name, raw, ok := strings.Cut(header, " ")
	return raw, ok && strings.EqualFold(name, scheme) && raw != "" && !strings.ContainsAny(raw, " \t\r\n")
}

func (api *api) CreateSession(ctx context.Context, _ CreateSessionRequestObject) (CreateSessionResponseObject, error) {
	issued, err := api.Sessions.Exchange(ctx, credentialFromContext(ctx).value)
	switch {
	case err == nil:
		return CreateSession201JSONResponse{Token: issued.Token, ExpiresAt: issued.ExpiresAt}, nil
	case errors.Is(err, auth.ErrUnauthenticated):
		body := newAPIError(ctx, http.StatusUnauthorized, APIErrorCodeUnauthenticated, initDataInvalidMessage, nil).body
		return CreateSession401JSONResponse{UnauthenticatedJSONResponse(body)}, nil
	case errors.Is(err, auth.ErrAccessDenied):
		body := newAPIError(ctx, http.StatusForbidden, APIErrorCodeAccessDenied, auth.ErrAccessDenied.Error(), nil).body
		return CreateSession403JSONResponse{AccessDeniedJSONResponse(body)}, nil
	default:
		return CreateSession500JSONResponse{api.internalError(ctx, "create_session", err)}, nil
	}
}

// DeleteSession revokes the presented session; a session presented in
// sessionCookie also loses its cookie.
func (api *api) DeleteSession(ctx context.Context, _ DeleteSessionRequestObject) (DeleteSessionResponseObject, error) {
	presented := credentialFromContext(ctx)
	if err := api.Sessions.Revoke(ctx, presented.value); err != nil {
		return DeleteSession500JSONResponse{api.internalError(ctx, "delete_session", err)}, nil
	}
	var revoked DeleteSession204Response
	if presented.cookie {
		removal := expiredCookie(sessionCookie).String()
		revoked.Headers.SetCookie = &removal
	}
	return revoked, nil
}
