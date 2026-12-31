package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"crypto-scanner/internal/auth"
	"crypto-scanner/internal/httpapi"
	"crypto-scanner/internal/platform/logging"
)

// validInitData is the init data that initDataStub accepts.
const validInitData = "user=alice&hash=valid"

// initDataStub accepts only validInitData, issued to Telegram user 424242.
type initDataStub struct{}

func (initDataStub) Verify(raw string) (int64, error) {
	if raw != validInitData {
		return 0, auth.ErrUnauthenticated
	}
	return 424242, nil
}

var fixtureNow = time.Date(2026, time.August, 5, 4, 10, 0, 0, time.UTC)

// testAuth is the authentication of the API over a store, on the clock
// fixtureNow.
type testAuth struct {
	sessions      *auth.Sessions
	apiTokens     *auth.APITokens
	authenticator *auth.Authenticator
}

func newTestAuth(store *memorySessionStore, administratorTelegramID int64) testAuth {
	logger := logging.New(io.Discard, "error", logging.Options{})
	now := func() time.Time { return fixtureNow }
	sessions := auth.NewSessions(store, initDataStub{}, 24*time.Hour, logger, auth.SessionOptions{Now: now})
	apiTokens := auth.NewAPITokens(store, logger, auth.APITokensOptions{Now: now})
	return testAuth{sessions: sessions, apiTokens: apiTokens, authenticator: auth.NewAuthenticator(sessions, apiTokens, administratorTelegramID)}
}

// handler builds the API with this authentication.
func (testAuth testAuth) handler() http.Handler {
	return newTestHandler(logging.New(io.Discard, "error", logging.Options{}), httpapi.Dependencies{
		Readiness: readinessStub{}, Sessions: testAuth.sessions, Authenticator: testAuth.authenticator, APITokens: testAuth.apiTokens,
	}, httpapi.Options{})
}

func exchange(handler http.Handler, authorization string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestExchangedSessionReachesProtectedHandler(t *testing.T) {
	want := auth.User{ID: 7, TelegramID: 424242, Username: "alice", DisplayName: "Alice"}
	store := &memorySessionStore{find: func(_ context.Context, telegramID int64) (auth.User, error) {
		if telegramID != want.TelegramID {
			t.Fatalf("telegram ID = %d, want %d", telegramID, want.TelegramID)
		}
		return want, nil
	}}
	testAuth := newTestAuth(store, 0)

	exchanged := exchange(testAuth.handler(), "tma "+validInitData)
	if exchanged.Code != http.StatusCreated {
		t.Fatalf("exchange status = %d, body = %s", exchanged.Code, exchanged.Body.String())
	}
	var session struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(exchanged.Body.Bytes(), &session); err != nil || session.Token == "" {
		t.Fatalf("decode session: %v, %q", err, exchanged.Body.String())
	}
	for hash := range store.sessions {
		if strings.Contains(hash, session.Token) {
			t.Fatal("session store holds the raw token")
		}
	}

	handler := httpapi.RequireSession(testAuth.authenticator, logging.New(io.Discard, "error", logging.Options{}))(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		got, ok := httpapi.UserFromContext(request.Context())
		want.SessionExpiresAt = fixtureNow.Add(24 * time.Hour)
		if !ok || got != want {
			t.Fatalf("authenticated user = %#v, %t; want %#v, true", got, ok, want)
		}
		response.WriteHeader(http.StatusNoContent)
	}))
	// The scheme matches case-insensitively (RFC 9110).
	for _, scheme := range []string{"Bearer", "bearer"} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
		request.Header.Set("Authorization", scheme+" "+session.Token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		if response.Code != http.StatusNoContent {
			t.Fatalf("%s status = %d, want 204", scheme, response.Code)
		}
	}
}

func TestInvalidTelegramCredentialsAreUnauthenticated(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
	}{
		{name: "missing header"},
		{name: "wrong scheme", authorization: "Bearer " + validInitData},
		{name: "scheme has one separator", authorization: "tma  " + validInitData},
		{name: "rejected init data", authorization: "tma " + strings.Replace(validInitData, "alice", "mallory", 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &memorySessionStore{find: func(context.Context, int64) (auth.User, error) {
				t.Fatal("user store called for unauthenticated request")
				return auth.User{}, nil
			}}

			response := exchange(newTestAuth(store, 0).handler(), test.authorization)

			assertErrorResponse(t, response, http.StatusUnauthorized, "unauthenticated")
			if len(store.sessions) != 0 {
				t.Fatal("session was created")
			}
			body := response.Body.String()
			if strings.Contains(body, validInitData) ||
				test.authorization != "" && strings.Contains(body, test.authorization) {
				t.Fatalf("response exposed authentication material: %q", body)
			}
		})
	}
}

func TestTelegramUserMustExistInTheStore(t *testing.T) {
	tests := []struct {
		name       string
		storeReply auth.User
		storeError error
		wantStatus int
		wantCode   string
	}{
		{name: "unknown", storeError: auth.ErrUserNotFound, wantStatus: http.StatusForbidden, wantCode: "access_denied"},
		{name: "store failure", storeError: errors.New("database unavailable: secret detail"), wantStatus: http.StatusInternalServerError, wantCode: "internal_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &memorySessionStore{find: func(context.Context, int64) (auth.User, error) { return test.storeReply, test.storeError }}

			response := exchange(newTestAuth(store, 0).handler(), "tma "+validInitData)

			assertErrorResponse(t, response, test.wantStatus, test.wantCode)
			if strings.Contains(response.Body.String(), "secret detail") {
				t.Fatalf("response exposed store error: %q", response.Body.String())
			}
		})
	}
}

func TestAuthenticationErrorCarriesTheRequestIDWithoutExposingCredentials(t *testing.T) {
	store := &memorySessionStore{find: func(context.Context, int64) (auth.User, error) {
		t.Fatal("user store called for an unknown session")
		return auth.User{}, nil
	}}
	middleware := httpapi.RequireSession(newTestAuth(store, 0).authenticator, logging.New(io.Discard, "error", logging.Options{}))
	handler := middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("protected handler was reached")
	}))
	const unknownToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	request := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	request.Header.Set("Authorization", "Bearer "+unknownToken)
	response := httptest.NewRecorder()
	response.Header().Set("X-Request-ID", "request-11")

	handler.ServeHTTP(response, request)

	var body struct {
		RequestID string `json:"request_id"`
		Error     struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Code != http.StatusUnauthorized || body.Error.Code != "unauthenticated" {
		t.Errorf("status = %d, code = %q; want 401 unauthenticated", response.Code, body.Error.Code)
	}
	if body.RequestID != "request-11" {
		t.Errorf("request_id = %q, want request-11", body.RequestID)
	}
	if strings.Contains(response.Body.String(), unknownToken) {
		t.Fatalf("response exposed authentication material: %q", response.Body.String())
	}
}

// A Mini App sign-in and a browser sign-in never end each other's session.
func TestSignInsKeepSessionsOfTheOtherKind(t *testing.T) {
	testAuth := newTestAuth(&memorySessionStore{find: func(context.Context, int64) (auth.User, error) {
		return auth.User{ID: 7, TelegramID: 424242}, nil
	}}, 0)
	issue := func(sign func() (auth.IssuedSession, error)) string {
		t.Helper()
		issued, err := sign()
		if err != nil {
			t.Fatal(err)
		}
		return issued.Token
	}
	exchange := func() (auth.IssuedSession, error) { return testAuth.sessions.Exchange(t.Context(), validInitData) }
	browser := func() (auth.IssuedSession, error) { return testAuth.sessions.IssueBrowser(t.Context(), 424242) }
	replacedMiniApp, replacedBrowser := issue(exchange), issue(browser)
	miniApp := issue(exchange)
	if _, err := testAuth.authenticator.Authenticate(t.Context(), replacedBrowser); err != nil {
		t.Fatalf("browser session after a Mini App sign-in: %v", err)
	}
	issue(browser)
	if _, err := testAuth.authenticator.Authenticate(t.Context(), miniApp); err != nil {
		t.Fatalf("Mini App session after a browser sign-in: %v", err)
	}
	for _, token := range []string{replacedMiniApp, replacedBrowser} {
		if _, err := testAuth.authenticator.Authenticate(t.Context(), token); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Fatalf("replaced session error = %v, want ErrUnauthenticated", err)
		}
	}
}

// memorySessionStore keeps sessions and API tokens in memory, keyed by token
// hash.
type memorySessionStore struct {
	find      func(context.Context, int64) (auth.User, error)
	mu        sync.Mutex
	sessions  map[string]auth.NewSession
	users     map[int64]auth.User
	apiTokens map[string]memoryAPIToken
	lastID    int64
	touches   int
	// touchErr fails recording the last use of API tokens.
	touchErr error
}

type memoryAPIToken struct {
	auth.APIToken
	userID int64
}

func (store *memorySessionStore) FindByTelegramID(ctx context.Context, telegramID int64) (auth.User, error) {
	user, err := store.find(ctx, telegramID)
	if err == nil {
		store.mu.Lock()
		defer store.mu.Unlock()
		if store.users == nil {
			store.users = make(map[int64]auth.User)
		}
		store.users[user.ID] = user
	}
	return user, err
}

func (store *memorySessionStore) CreateSession(_ context.Context, session auth.NewSession) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.sessions == nil {
		store.sessions = make(map[string]auth.NewSession)
	}
	maps.DeleteFunc(store.sessions, func(_ string, stored auth.NewSession) bool {
		return stored.UserID == session.UserID && stored.Kind == session.Kind
	})
	store.sessions[string(session.TokenHash)] = session
	return nil
}

func (store *memorySessionStore) FindSession(_ context.Context, tokenHash []byte) (auth.Session, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	session, ok := store.sessions[string(tokenHash)]
	if !ok {
		return auth.Session{}, auth.ErrSessionNotFound
	}
	return auth.Session{User: store.users[session.UserID], ExpiresAt: session.ExpiresAt}, nil
}

func (store *memorySessionStore) ExtendSession(_ context.Context, tokenHash []byte, expiresAt time.Time, minimumExtension time.Duration) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if session, ok := store.sessions[string(tokenHash)]; ok && !session.ExpiresAt.After(expiresAt.Add(-minimumExtension)) {
		session.ExpiresAt = expiresAt
		store.sessions[string(tokenHash)] = session
	}
	return nil
}

func (store *memorySessionStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	delete(store.sessions, string(tokenHash))
	return nil
}

func (store *memorySessionStore) DeleteExpiredSessions(context.Context, time.Time) (int64, error) {
	return 0, nil
}

func (store *memorySessionStore) CreateAPIToken(_ context.Context, token auth.NewAPIToken) (int64, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.apiTokens == nil {
		store.apiTokens = make(map[string]memoryAPIToken)
	}
	store.lastID++
	store.apiTokens[string(token.TokenHash)] = memoryAPIToken{APIToken: auth.APIToken{ID: store.lastID, Name: token.Name, CreatedAt: token.CreatedAt}, userID: token.UserID}
	return store.lastID, nil
}

func (store *memorySessionStore) ListAPITokens(_ context.Context, userID int64) ([]auth.APIToken, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	var tokens []auth.APIToken
	for _, token := range store.apiTokens {
		if token.userID == userID {
			tokens = append(tokens, token.APIToken)
		}
	}
	return tokens, nil
}

func (store *memorySessionStore) DeleteAPIToken(_ context.Context, userID, id int64) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	for hash, token := range store.apiTokens {
		if token.ID == id && token.userID == userID {
			delete(store.apiTokens, hash)
			return nil
		}
	}
	return auth.ErrAPITokenNotFound
}

func (store *memorySessionStore) FindAPIToken(_ context.Context, tokenHash []byte) (auth.StoredAPIToken, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	token, ok := store.apiTokens[string(tokenHash)]
	if !ok {
		return auth.StoredAPIToken{}, auth.ErrAPITokenNotFound
	}
	return auth.StoredAPIToken{ID: token.ID, User: store.users[token.userID], LastUsedAt: token.LastUsedAt}, nil
}

func (store *memorySessionStore) TouchAPIToken(_ context.Context, id int64, usedAt time.Time, minimumInterval time.Duration) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.touchErr != nil {
		return store.touchErr
	}
	for hash, token := range store.apiTokens {
		if token.ID == id && !token.LastUsedAt.After(usedAt.Add(-minimumInterval)) {
			token.LastUsedAt = usedAt
			store.apiTokens[hash] = token
			store.touches++
		}
	}
	return nil
}

func assertErrorResponse(t *testing.T, response *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if response.Code != wantStatus {
		t.Errorf("status = %d, want %d", response.Code, wantStatus)
	}
	if response.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", response.Header().Get("Content-Type"))
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error.Code != wantCode {
		t.Errorf("error code = %q, want %q", body.Error.Code, wantCode)
	}
}
