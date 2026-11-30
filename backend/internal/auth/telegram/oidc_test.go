package telegram

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"

	"crypto-scanner/internal/auth"
)

// fakeProvider is a Telegram OpenID Connect provider whose token endpoint
// answers the code "code" with idToken, once it has the PKCE verifier and
// client credentials of the sign-in.
type fakeProvider struct {
	*httptest.Server
	key      *rsa.PrivateKey
	verifier string
	idToken  string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /jwks", func(response http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(response).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "key", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(response http.ResponseWriter, request *http.Request) {
		clientID, secret, _ := request.BasicAuth()
		if request.PostFormValue("code") != "code" || request.PostFormValue("code_verifier") != provider.verifier || clientID != "123" || secret != "secret" {
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusBadRequest)
			_, _ = response.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 3600, "id_token": provider.idToken})
	})
	provider.Server = httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	return provider
}

// sign returns an ID token with the claims, signed by the provider's key.
func (provider *fakeProvider) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: provider.key}, (&jose.SignerOptions{}).WithHeader("kid", "key"))
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(claims)
	signed, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// A sign-in yields the Telegram user ID only from an ID token signed by the
// provider for this client and bound to the sign-in's nonce.
func TestLoginFinishVerifiesTheIDToken(t *testing.T) {
	provider := newFakeProvider(t)
	login := newLogin(t.Context(), oidc.ProviderConfig{
		IssuerURL:  provider.URL,
		AuthURL:    provider.URL + "/auth",
		TokenURL:   provider.URL + "/token",
		JWKSURL:    provider.URL + "/jwks",
		Algorithms: []string{oidc.RS256},
	}, "123", "secret", "https://scanner.example/api/v1/auth/telegram/callback")
	address, challenge := login.Begin()
	query := mustQuery(t, address)
	if query.Get("state") != challenge.State || query.Get("nonce") != challenge.Nonce || query.Get("code_challenge_method") != "S256" || query.Get("scope") != "openid profile" {
		t.Fatalf("authorization address = %q", address)
	}
	provider.verifier = challenge.Verifier
	valid := func() map[string]any {
		return map[string]any{"iss": provider.URL, "aud": "123", "sub": "subject", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": challenge.Nonce, "id": "987654321"}
	}
	tests := []struct {
		name    string
		claims  func(map[string]any)
		code    string
		wantErr error
	}{
		{name: "valid", claims: func(map[string]any) {}, code: "code"},
		{name: "foreign nonce", claims: func(claims map[string]any) { claims["nonce"] = "other" }, code: "code", wantErr: auth.ErrUnauthenticated},
		{name: "no nonce", claims: func(claims map[string]any) { delete(claims, "nonce") }, code: "code", wantErr: auth.ErrUnauthenticated},
		{name: "another client", claims: func(claims map[string]any) { claims["aud"] = "456" }, code: "code", wantErr: auth.ErrUnauthenticated},
		{name: "expired", claims: func(claims map[string]any) { claims["exp"] = time.Now().Add(-time.Hour).Unix() }, code: "code", wantErr: auth.ErrUnauthenticated},
		{name: "no Telegram ID", claims: func(claims map[string]any) { delete(claims, "id") }, code: "code", wantErr: auth.ErrUnauthenticated},
		{name: "rejected code", claims: func(map[string]any) {}, code: "stale", wantErr: auth.ErrUnauthenticated},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			claims := valid()
			test.claims(claims)
			provider.idToken = provider.sign(t, claims)

			telegramID, err := login.Finish(t.Context(), test.code, challenge)

			if !errors.Is(err, test.wantErr) || test.wantErr == nil && telegramID != 987654321 {
				t.Fatalf("Finish() = %d, %v; want 987654321, %v", telegramID, err, test.wantErr)
			}
		})
	}
}

func mustQuery(t *testing.T, address string) url.Values {
	t.Helper()
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Query()
}
