package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"crypto-scanner/internal/auth"
)

// telegramProvider is the Telegram OpenID Connect provider, as its discovery
// document (https://oauth.telegram.org/.well-known/openid-configuration)
// describes it. It is fixed here rather than discovered, so the service starts
// while Telegram is unreachable. Of the algorithms Telegram signs with, EdDSA
// and ES256K are not offered with the profile scope this sign-in needs.
var telegramProvider = oidc.ProviderConfig{
	IssuerURL:  "https://oauth.telegram.org",
	AuthURL:    "https://oauth.telegram.org/auth",
	TokenURL:   "https://oauth.telegram.org/token",
	JWKSURL:    "https://oauth.telegram.org/.well-known/jwks.json",
	Algorithms: []string{oidc.RS256, oidc.ES256},
}

// oidcTimeout bounds each request to the provider.
const oidcTimeout = 10 * time.Second

// Login signs browsers in with Telegram OpenID Connect: the authorization
// code flow with PKCE (S256) and a nonce bound into the ID token.
type Login struct {
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

// NewLogin returns the sign-in of the bot whose OpenID Connect client is
// clientID; Telegram redirects browsers back to redirectURL. It makes no
// requests: Telegram's signing keys are fetched when the first ID token is
// verified.
func NewLogin(ctx context.Context, clientID, clientSecret, redirectURL string) *Login {
	return newLogin(ctx, telegramProvider, clientID, clientSecret, redirectURL)
}

func newLogin(ctx context.Context, providerConfig oidc.ProviderConfig, clientID, clientSecret, redirectURL string) *Login {
	client := &http.Client{Timeout: oidcTimeout}
	// The context only carries the client for the signing key requests.
	provider := providerConfig.NewProvider(oidc.ClientContext(ctx, client))
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	return &Login{
		config: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			Endpoint:     endpoint,
			RedirectURL:  redirectURL,
			Scopes:       []string{oidc.ScopeOpenID, "profile"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
		client:   client,
	}
}

// Begin starts a sign-in: it returns the Telegram authorization address to
// send the browser to and the challenge the browser keeps until the callback.
func (login *Login) Begin() (string, auth.LoginChallenge) {
	challenge := auth.LoginChallenge{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier()}
	address := login.config.AuthCodeURL(challenge.State, oidc.Nonce(challenge.Nonce), oauth2.S256ChallengeOption(challenge.Verifier))
	return address, challenge
}

// Finish exchanges the authorization code of a sign-in for its ID token,
// verifies the token's signature, issuer, audience, expiry, and nonce, and
// returns the Telegram user ID it was issued for. The caller has already
// matched the state of the callback with challenge.State. It fails with
// auth.ErrUnauthenticated when Telegram rejects the code or the token is
// invalid; other errors, such as Telegram being unreachable, are unexpected.
func (login *Login) Finish(ctx context.Context, code string, challenge auth.LoginChallenge) (int64, error) {
	ctx = oidc.ClientContext(ctx, login.client)
	token, err := login.config.Exchange(ctx, code, oauth2.VerifierOption(challenge.Verifier))
	if err != nil {
		if _, rejected := errors.AsType[*oauth2.RetrieveError](err); rejected {
			return 0, fmt.Errorf("exchange authorization code: %w: %w", auth.ErrUnauthenticated, err)
		}
		return 0, fmt.Errorf("exchange authorization code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return 0, fmt.Errorf("token response has no ID token: %w", auth.ErrUnauthenticated)
	}
	idToken, err := login.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return 0, fmt.Errorf("verify ID token: %w: %w", auth.ErrUnauthenticated, err)
	}
	if idToken.Nonce == "" || idToken.Nonce != challenge.Nonce {
		return 0, fmt.Errorf("ID token nonce does not match the sign-in: %w", auth.ErrUnauthenticated)
	}
	// Telegram sends the user ID as a JSON string.
	var claims struct {
		ID int64 `json:"id,string"`
	}
	if err := idToken.Claims(&claims); err != nil || claims.ID <= 0 {
		return 0, fmt.Errorf("ID token has no Telegram user ID: %w", auth.ErrUnauthenticated)
	}
	return claims.ID, nil
}

// randomString returns 32 random bytes, base64url-encoded.
func randomString() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}
