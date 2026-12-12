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

	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrIssuerUnavailable = errors.New("the OpenID Connect issuer's discovery document is unavailable; check the issuer URL and that the API can reach it")

// Token is what a verified bearer token says.
type Token struct {
	Identity workspace.Identity
	Expiry   time.Time
}

// OIDCVerifier checks bearer tokens against one OpenID Connect issuer: its
// signature by a key in the issuer's JWKS, the issuer, the audience and the
// expiry. It fetches the discovery document on first use, and again after a
// failure, so the API starts while the issuer is down.
type OIDCVerifier struct {
	Client   *http.Client
	Issuer   string
	Audience string

	mu       sync.Mutex
	verifier *oidc.IDTokenVerifier
}

// Verify returns an error wrapping auth.ErrInvalidToken for a token it
// refuses, and ErrIssuerUnavailable when it can't check tokens at all.
func (v *OIDCVerifier) Verify(ctx context.Context, raw string) (Token, error) {
	verifier, err := v.load(ctx)
	if err != nil {
		return Token{}, err
	}
	t, err := verifier.Verify(ctx, raw)
	if err != nil {
		return Token{}, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
	}
	return Token{Identity: workspace.Identity{Issuer: t.Issuer, Subject: t.Subject}, Expiry: t.Expiry}, nil
}

func (v *OIDCVerifier) load(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.verifier != nil {
		return v.verifier, nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, v.Client), v.Issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIssuerUnavailable, err)
	}
	v.verifier = provider.Verifier(&oidc.Config{ClientID: v.Audience})
	return v.verifier, nil
}
