package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"crypto-scanner/internal/auth"
)

// Sessions exchanges Telegram init data for session tokens and revokes them.
// Exchange fails with auth.ErrUnauthenticated or auth.ErrAccessDenied.
type Sessions interface {
	Exchange(ctx context.Context, rawInitData string) (auth.IssuedSession, error)
	Revoke(ctx context.Context, token string) error
}

// Authenticator finds the user of the session or API token of an HTTP or
// WebSocket request. It fails with auth.ErrUnauthenticated.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (auth.User, error)
}

type userContextKey struct{}

// credentialContextKey holds the presented credential: the init data of a
// session exchange, or the session token of an authenticated request.
type credentialContextKey struct{}

// UserFromContext returns the application user attached by the authentication middleware.
func UserFromContext(ctx context.Context) (auth.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(auth.User)
	return user, ok
}

func credentialFromContext(ctx context.Context) string {
	credential, _ := ctx.Value(credentialContextKey{}).(string)
	return credential
}

// Authentication failure messages shared by HTTP and WebSocket clients.
const (
	authenticationRequiredMessage = "Authentication is required"
	sessionInvalidMessage         = "Session is invalid or expired"
	initDataInvalidMessage        = "Telegram authentication is invalid or expired"
)

// requireSession protects handlers with "Authorization: Bearer <session token>".
func requireSession(authenticator Authenticator, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
			token, ok := authorizationCredential(request.Header.Get("Authorization"), "Bearer")
			if !ok {
				writeAPIError(response, http.StatusUnauthorized, "unauthenticated", authenticationRequiredMessage, nil)
				return
			}
			user, err := authenticator.Authenticate(request.Context(), token)
			if err != nil {
				writeAuthenticationError(response, request, logger, err)
				return
			}
			ctx := context.WithValue(request.Context(), userContextKey{}, user)
			ctx = context.WithValue(ctx, credentialContextKey{}, token)
			next.ServeHTTP(response, request.WithContext(ctx))
		})
	}
}

// writeAuthenticationError answers a request whose token Authenticator.Authenticate
// rejected: 401 for an invalid token, 500 for any other failure, which is
// logged.
func writeAuthenticationError(response http.ResponseWriter, request *http.Request, logger *slog.Logger, err error) {
	if errors.Is(err, auth.ErrUnauthenticated) {
		writeAPIError(response, http.StatusUnauthorized, "unauthenticated", sessionInvalidMessage, nil)
		return
	}
	attributes := append([]any{"module", "httpapi", "operation", "authenticate"}, requestAttributes(request.Context())...)
	attributes = append(attributes, "error", err)
	if clientGone(request.Context(), err) {
		logger.InfoContext(request.Context(), "session authentication canceled by the client", attributes...)
	} else {
		logger.ErrorContext(request.Context(), "session authentication failed", attributes...)
	}
	writeAPIError(response, http.StatusInternalServerError, "internal_error", "Internal server error", nil)
}

// requireInitData passes "Authorization: tma <init data>" to the session
// exchange, which verifies it.
func requireInitData(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		initData, ok := authorizationCredential(request.Header.Get("Authorization"), "tma")
		if !ok {
			writeAPIError(response, http.StatusUnauthorized, "unauthenticated", authenticationRequiredMessage, nil)
			return
		}
		next.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), credentialContextKey{}, initData)))
	})
}

// requireAdministrator rejects authenticated users other than the scanner
// administrator. It runs after requireSession.
func requireAdministrator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if user, ok := UserFromContext(request.Context()); !ok || !user.Administrator {
			writeAPIError(response, http.StatusForbidden, "administrator_required", "Only the scanner administrator can change scanner settings", nil)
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
				writeAPIError(response, http.StatusForbidden, "session_required", message, nil)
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
	issued, err := api.Sessions.Exchange(ctx, credentialFromContext(ctx))
	switch {
	case err == nil:
		return CreateSession201JSONResponse{Token: issued.Token, ExpiresAt: issued.ExpiresAt}, nil
	case errors.Is(err, auth.ErrUnauthenticated):
		body := newAPIError(ctx, http.StatusUnauthorized, "unauthenticated", initDataInvalidMessage, nil).body
		return CreateSession401JSONResponse{UnauthenticatedJSONResponse(body)}, nil
	case errors.Is(err, auth.ErrAccessDenied):
		body := newAPIError(ctx, http.StatusForbidden, "access_denied", auth.ErrAccessDenied.Error(), nil).body
		return CreateSession403JSONResponse{AccessDeniedJSONResponse(body)}, nil
	default:
		return CreateSession500JSONResponse{api.internalError(ctx, "create_session", err)}, nil
	}
}

func (api *api) DeleteSession(ctx context.Context, _ DeleteSessionRequestObject) (DeleteSessionResponseObject, error) {
	if err := api.Sessions.Revoke(ctx, credentialFromContext(ctx)); err != nil {
		return DeleteSession500JSONResponse{api.internalError(ctx, "delete_session", err)}, nil
	}
	return DeleteSession204Response{}, nil
}
