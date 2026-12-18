// Package oidctest is a test OpenID Connect issuer: it serves a discovery
// document and a JWKS, mints RS256 tokens with any subject, audience and
// expiry, and runs the authorization code flow with PKCE for registered
// clients, asking whoever signs in which subject to be. The unit tests and
// the kind end-to-end test both use it.
package oidctest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

const keyID = "test"

type Issuer struct {
	URL string
	// AuthorizeURL is the base URL browsers reach the issuer at, when it
	// differs from URL. Empty means URL.
	AuthorizeURL string
	// Clients maps each client ID /token accepts to its secret.
	Clients map[string]string
	// Now is the issuer's clock; nil means time.Now.
	Now func() time.Time
	// TTL is how long the tokens /token mints last; zero means an hour.
	TTL time.Duration

	key    *rsa.PrivateKey
	signer jose.Signer

	mu      sync.Mutex
	codes   map[string]grant
	refresh map[string]grant
}

func New(url string) (*Issuer, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", keyID))
	if err != nil {
		return nil, err
	}
	return &Issuer{URL: url, Clients: map[string]string{}, key: key, signer: signer, codes: map[string]grant{}, refresh: map[string]grant{}}, nil
}

// Handler serves the discovery document, the JWKS, /authorize and /token.
func (i *Issuer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		authorize := i.AuthorizeURL
		if authorize == "" {
			authorize = i.URL
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                                i.URL,
			"authorization_endpoint":                authorize + "/authorize",
			"token_endpoint":                        i.URL + "/token",
			"jwks_uri":                              i.URL + "/keys",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"code_challenge_methods_supported":      []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &i.key.PublicKey, KeyID: keyID, Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("GET /authorize", i.authorize)
	mux.HandleFunc("POST /token", i.token)
	return mux
}

// Mint signs a token from this issuer.
func (i *Issuer) Mint(subject, audience string, expiry time.Time) (string, error) {
	return i.MintClaims(subject, audience, expiry, nil)
}

// MintClaims signs a token that also carries extra, such as the repository
// and ref claims of a CI job's identity token.
func (i *Issuer) MintClaims(subject, audience string, expiry time.Time, extra map[string]any) (string, error) {
	return i.mint(subject, audience, "", expiry, extra)
}

func (i *Issuer) mint(subject, audience, nonce string, expiry time.Time, extra map[string]any) (string, error) {
	claims := jwt.Claims{
		Issuer:   i.URL,
		Subject:  subject,
		Audience: jwt.Audience{audience},
		Expiry:   jwt.NewNumericDate(expiry),
		IssuedAt: jwt.NewNumericDate(i.now()),
	}
	builder := jwt.Signed(i.signer).Claims(claims)
	if nonce != "" {
		builder = builder.Claims(map[string]any{"nonce": nonce})
	}
	if extra != nil {
		builder = builder.Claims(extra)
	}
	token, err := builder.Serialize()
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return token, nil
}

func (i *Issuer) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
