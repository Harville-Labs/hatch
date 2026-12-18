package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrTokenFromToken = errors.New("API tokens are made and revoked only from the web app's Account page while signed in; a request with a bearer token can't change them")

// TokenView is one of the caller's API tokens, without its secret.
type TokenView struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Expired   bool      `json:"expired"`
}

type TokenList struct {
	Tokens []TokenView `json:"tokens"`
}

type TokenInput struct {
	Name      string `json:"name"`
	ExpiresIn string `json:"expiresIn,omitempty"`
}

// CreatedToken answers a new token's secret, the only time hatch shows it.
type CreatedToken struct {
	TokenView
	Token string `json:"token"`
}

func (s *Service) tokenList(tokens []workspace.APIToken) TokenList {
	now := s.Now()
	out := TokenList{Tokens: make([]TokenView, 0, len(tokens))}
	for _, t := range tokens {
		out.Tokens = append(out.Tokens, tokenView(t, now))
	}
	slices.SortFunc(out.Tokens, func(a, b TokenView) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

func tokenView(t workspace.APIToken, now time.Time) TokenView {
	return TokenView{Name: t.Name, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, Expired: !now.Before(t.ExpiresAt)}
}

func (s *Service) Tokens(ctx context.Context, caller workspace.Name) (TokenList, error) {
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return TokenList{}, err
	}
	return s.tokenList(sandbox.TokensOf(user)), nil
}

// CreateToken makes a token, keeps only its hash, and answers it once.
func (s *Service) CreateToken(ctx context.Context, caller workspace.Name, in TokenInput) (CreatedToken, error) {
	ttl, err := workspace.ParseTokenTTL(in.ExpiresIn)
	if err != nil {
		return CreatedToken{}, err
	}
	raw, err := workspace.NewToken(rand.Text())
	if err != nil {
		return CreatedToken{}, err
	}
	var made workspace.APIToken
	if err := s.changeTokens(ctx, caller, func(tokens []workspace.APIToken) ([]workspace.APIToken, error) {
		next, t, err := workspace.AddToken(tokens, in.Name, workspace.HashToken(raw), s.Now(), ttl)
		made = t
		return next, err
	}); err != nil {
		return CreatedToken{}, err
	}
	return CreatedToken{TokenView: tokenView(made, s.Now()), Token: raw}, nil
}

func (s *Service) RevokeToken(ctx context.Context, caller workspace.Name, name string) (TokenList, error) {
	var out TokenList
	err := s.changeTokens(ctx, caller, func(tokens []workspace.APIToken) ([]workspace.APIToken, error) {
		next, err := workspace.RevokeToken(tokens, name)
		out = s.tokenList(next)
		return next, err
	})
	return out, err
}

func (s *Service) changeTokens(ctx context.Context, caller workspace.Name, change func([]workspace.APIToken) ([]workspace.APIToken, error)) error {
	defer s.lock(caller)()
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return err
	}
	next, err := change(sandbox.TokensOf(user))
	if err != nil {
		return err
	}
	_, err = s.Fleet.SetAPITokens(ctx, caller, user.ResourceVersion, next)
	return err
}

// bearerCaller maps a bearer token to its User: an API token by its hash,
// and anything else as an ID token from the issuer v trusts. It wraps
// auth.ErrInvalidToken for a token it refuses.
func (s *Service) bearerCaller(ctx context.Context, v Verifier, raw string) (workspace.Name, time.Time, error) {
	if !workspace.IsToken(raw) {
		name, token, err := identify(ctx, v, s.Fleet, raw)
		return name, token.Expiry, err
	}
	if !workspace.WellFormed(raw) {
		return "", time.Time{}, fmt.Errorf("%w: %w", auth.ErrInvalidToken, workspace.ErrTokenUnknown)
	}
	name, err := s.Fleet.TokenOwner(ctx, workspace.HashToken(raw), s.Now())
	if errors.Is(err, workspace.ErrTokenUnknown) {
		return "", time.Time{}, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
	}
	return name, time.Time{}, err
}

func (s *webServer) tokenRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/tokens", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.Tokens(r.Context(), user)
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("POST /api/tokens", s.signedIn(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in TokenInput
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"name": "<a name>", "expiresIn": "<a duration such as 720h, optional>"}: %v`, err))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		created, err := s.service.CreateToken(r.Context(), user, in)
		s.respond(w, http.StatusCreated, created, err)
	}))
	mux.Handle("DELETE /api/tokens/{name}", s.signedIn(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.RevokeToken(r.Context(), user, r.PathValue("name"))
		s.respond(w, http.StatusOK, list, err)
	}))
}

// signedIn runs h only for a browser session, never for a bearer token, so
// a leaked token can't make itself a successor.
func (s *webServer) signedIn(h webHandler) http.Handler {
	authed := s.authed(h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			writeJSONError(w, http.StatusForbidden, ErrTokenFromToken.Error())
			return
		}
		authed.ServeHTTP(w, r)
	})
}
