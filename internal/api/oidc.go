package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"golang.org/x/oauth2"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrIssuerUnavailable = errors.New("the OpenID Connect issuer's discovery document is unavailable; check the issuer URL and that the API can reach it")

// Token is what a verified token says.
type Token struct {
	Identity workspace.Identity
	Expiry   time.Time
	Nonce    string
}

// OIDCVerifier checks bearer tokens against one OpenID Connect issuer: its
// signature by a key in the issuer's JWKS, the issuer, the audience and the
// expiry. It fetches the discovery document on first use, and again after a
// failure, so the API starts while the issuer is down.
type OIDCVerifier struct {
	Client   *http.Client
	Issuer   string
	Audience string
	// Now is the clock expiry is checked against; nil means time.Now.
	Now func() time.Time

	mu       sync.Mutex
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
}

// Verify returns an error wrapping auth.ErrInvalidToken for a token it
// refuses, and ErrIssuerUnavailable when it can't check tokens at all.
func (v *OIDCVerifier) Verify(ctx context.Context, raw string) (Token, error) {
	t, err := v.idToken(ctx, raw)
	if err != nil {
		return Token{}, err
	}
	return Token{Identity: workspace.Identity{Issuer: t.Issuer, Subject: t.Subject}, Expiry: t.Expiry, Nonce: t.Nonce}, nil
}

func (v *OIDCVerifier) idToken(ctx context.Context, raw string) (*oidc.IDToken, error) {
	if err := v.load(ctx); err != nil {
		return nil, err
	}
	t, err := v.verifier.Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
	}
	return t, nil
}

// Endpoint returns the issuer's authorization and token endpoints from its
// discovery document.
func (v *OIDCVerifier) Endpoint(ctx context.Context) (oauth2.Endpoint, error) {
	if err := v.load(ctx); err != nil {
		return oauth2.Endpoint{}, err
	}
	return v.provider.Endpoint(), nil
}

func (v *OIDCVerifier) load(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.provider != nil {
		return nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, v.Client), v.Issuer)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrIssuerUnavailable, err)
	}
	v.provider = provider
	v.verifier = provider.Verifier(&oidc.Config{ClientID: v.Audience, Now: v.Now})
	return nil
}
