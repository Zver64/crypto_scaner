package httpapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/httpapi"
	"crypto-scanner/internal/platform/logging"
)

const (
	sessionCookie = "__Host-session"
	loginCookie   = "__Host-telegram-login"
	serviceURL    = "https://scanner.example"
)

var begunChallenge = auth.LoginChallenge{State: "state", Nonce: "nonce", Verifier: "verifier"}

// telegramLoginStub begins every sign-in with begunChallenge and finishes it
// with telegramID or err, recording the challenge it was given.
type telegramLoginStub struct {
	telegramID int64
	err        error
	finished   []auth.LoginChallenge
}

func (*telegramLoginStub) Begin() (string, auth.LoginChallenge) {
	return "https://oauth.telegram.org/auth?client_id=1", begunChallenge
}

func (stub *telegramLoginStub) Finish(_ context.Context, code string, challenge auth.LoginChallenge) (int64, error) {
	if code != "code" {
		return 0, auth.ErrUnauthenticated
	}
	stub.finished = append(stub.finished, challenge)
	return stub.telegramID, stub.err
}

func (testAuth testAuth) handlerWithLogin(login httpapi.TelegramLogin) http.Handler {
	return newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{
		Readiness: readinessStub{}, Sessions: testAuth.sessions, Authenticator: testAuth.authenticator, APITokens: testAuth.apiTokens, TelegramLogin: login,
	}, httpapi.Options{})
}

func responseCookie(response *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// The callback issues a session only for the browser that began the sign-in
// and an application user, always forgets the sign-in, and redirects to the
// application in every case.
func TestTelegramLoginCallback(t *testing.T) {
	alice := auth.User{ID: 7, TelegramID: 424242}
	tests := []struct {
		name         string
		challenge    bool
		state        string
		finishErr    error
		userErr      error
		wantFinish   bool
		wantLocation string
		wantSession  bool
	}{
		{name: "signed in", challenge: true, state: "state", wantFinish: true, wantLocation: "/", wantSession: true},
		{name: "not an application user", challenge: true, state: "state", userErr: auth.ErrUserNotFound, wantFinish: true, wantLocation: "/?auth_error=access_denied"},
		{name: "sign-in not begun in this browser", state: "state", wantLocation: "/"},
		{name: "foreign state", challenge: true, state: "other", wantLocation: "/"},
		{name: "Telegram rejects the sign-in", challenge: true, state: "state", finishErr: auth.ErrUnauthenticated, wantFinish: true, wantLocation: "/"},
		{name: "Telegram unavailable", challenge: true, state: "state", finishErr: errors.New("dial tcp: timeout"), wantFinish: true, wantLocation: "/"},
		{name: "store failure", challenge: true, state: "state", userErr: errors.New("database unavailable"), wantFinish: true, wantLocation: "/"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &memorySessionStore{find: func(context.Context, int64) (auth.User, error) { return alice, test.userErr }}
			login := &telegramLoginStub{telegramID: alice.TelegramID, err: test.finishErr}
			handler := newTestAuth(store, 0).handlerWithLogin(login)

			begin := httptest.NewRecorder()
			handler.ServeHTTP(begin, httptest.NewRequest(http.MethodGet, serviceURL+"/api/v1/auth/telegram/login", nil))
			if begin.Code != http.StatusFound || begin.Header().Get("Location") != "https://oauth.telegram.org/auth?client_id=1" {
				t.Fatalf("login status = %d, Location = %q", begin.Code, begin.Header().Get("Location"))
			}
			challengeCookie := responseCookie(begin, loginCookie)
			if challengeCookie == nil {
				t.Fatal("login set no challenge cookie")
			}

			request := httptest.NewRequest(http.MethodGet, serviceURL+httpapi.TelegramCallbackPath+"?code=code&state="+test.state, nil)
			if test.challenge {
				request.AddCookie(challengeCookie)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != http.StatusFound || response.Header().Get("Location") != test.wantLocation {
				t.Fatalf("callback status = %d, Location = %q; want 302, %q", response.Code, response.Header().Get("Location"), test.wantLocation)
			}
			if removed := responseCookie(response, loginCookie); removed == nil || removed.MaxAge >= 0 {
				t.Errorf("challenge cookie = %v, want removed", removed)
			}
			if len(login.finished) > 0 != test.wantFinish || test.wantFinish && login.finished[0] != begunChallenge {
				t.Errorf("finished with %v, want finish %t with %v", login.finished, test.wantFinish, begunChallenge)
			}
			session := responseCookie(response, sessionCookie)
			if (session != nil) != test.wantSession || len(store.sessions) > 0 != test.wantSession {
				t.Fatalf("session cookie = %v, stored sessions = %d; want session %t", session, len(store.sessions), test.wantSession)
			}
			if session != nil && !session.Expires.Equal(fixtureNow.Add(24*time.Hour)) {
				t.Errorf("session cookie expires %v, want the session expiry", session.Expires)
			}
		})
	}
}

// The sign-in routes need no session, so they must not read a body of any size.
func TestTelegramLoginBoundsTheRequestBody(t *testing.T) {
	const size = 4 << 20
	handler := newTestAuth(&memorySessionStore{}, 0).handlerWithLogin(&telegramLoginStub{})
	for _, path := range []string{"/api/v1/auth/telegram/login", httpapi.TelegramCallbackPath} {
		t.Run(path, func(t *testing.T) {
			body := strings.NewReader(strings.Repeat(" ", size))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, serviceURL+path, body))
			if read := size - body.Len(); response.Code != http.StatusFound || read > size/2 {
				t.Fatalf("status = %d, read %d bytes of the body", response.Code, read)
			}
		})
	}
}

// A request without an Authorization header may present the session cookie,
// and gets it back with the session's moved expiry; one that may change state
// must then come from the service's origin, which Bearer tokens, never sent
// by browsers on their own, need not.
func TestSessionCookieAuthentication(t *testing.T) {
	store := &memorySessionStore{find: func(context.Context, int64) (auth.User, error) { return auth.User{ID: 7, TelegramID: 424242}, nil }}
	testAuth := newTestAuth(store, 0)
	issued, err := testAuth.sessions.IssueBrowser(t.Context(), 424242)
	if err != nil {
		t.Fatal(err)
	}
	handler := httpapi.RequireSession(testAuth.authenticator, logging.New(io.Discard, "error", logging.Options{}))(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name          string
		method        string
		authorization string
		cookie        string
		origin        string
		wantStatus    int
		wantCode      string
	}{
		{name: "cookie read without origin", method: http.MethodGet, cookie: issued.Token, wantStatus: http.StatusNoContent},
		{name: "cookie write from the service", method: http.MethodPost, cookie: issued.Token, origin: serviceURL, wantStatus: http.StatusNoContent},
		{name: "cookie write without origin", method: http.MethodDelete, cookie: issued.Token, wantStatus: http.StatusForbidden, wantCode: "origin_mismatch"},
		{name: "cookie write from another site", method: http.MethodPost, cookie: issued.Token, origin: "https://attacker.example", wantStatus: http.StatusForbidden, wantCode: "origin_mismatch"},
		{name: "bearer write without origin", method: http.MethodPost, authorization: "Bearer " + issued.Token, wantStatus: http.StatusNoContent},
		{name: "Authorization header wins over cookie", method: http.MethodGet, authorization: "Basic " + issued.Token, cookie: issued.Token, wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
		{name: "invalid cookie", method: http.MethodGet, cookie: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
		{name: "no credentials", method: http.MethodGet, wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, serviceURL+"/api/v1/protected", nil)
			if test.authorization != "" {
				request.Header.Set("Authorization", test.authorization)
			}
			if test.cookie != "" {
				request.AddCookie(&http.Cookie{Name: sessionCookie, Value: test.cookie})
			}
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if test.wantCode == "" {
				if response.Code != test.wantStatus {
					t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
				}
				refreshed := responseCookie(response, sessionCookie)
				if test.cookie == "" && refreshed != nil || test.cookie != "" && (refreshed == nil || refreshed.Value != issued.Token || !refreshed.Expires.Equal(issued.ExpiresAt)) {
					t.Fatalf("session cookie = %v, want it refreshed %t", refreshed, test.cookie != "")
				}
				return
			}
			assertErrorResponse(t, response, test.wantStatus, test.wantCode)
		})
	}
}

// Signing out revokes the session either way, and removes the cookie only of
// a session it carried.
func TestDeleteSessionRemovesTheSessionCookie(t *testing.T) {
	for _, viaCookie := range []bool{true, false} {
		store := &memorySessionStore{find: func(context.Context, int64) (auth.User, error) { return auth.User{ID: 7, TelegramID: 424242}, nil }}
		testAuth := newTestAuth(store, 0)
		issued, err := testAuth.sessions.IssueBrowser(t.Context(), 424242)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodDelete, serviceURL+"/api/v1/auth/session", nil)
		if viaCookie {
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: issued.Token})
			request.Header.Set("Origin", serviceURL)
		} else {
			request.Header.Set("Authorization", "Bearer "+issued.Token)
		}
		response := httptest.NewRecorder()
		testAuth.handler().ServeHTTP(response, request)

		if response.Code != http.StatusNoContent || len(store.sessions) != 0 {
			t.Fatalf("cookie %t: status = %d, stored sessions = %d; want 204, 0", viaCookie, response.Code, len(store.sessions))
		}
		removed := responseCookie(response, sessionCookie)
		if viaCookie && (removed == nil || removed.MaxAge >= 0) || !viaCookie && removed != nil {
			t.Errorf("cookie %t: session cookie = %v", viaCookie, removed)
		}
	}
}
