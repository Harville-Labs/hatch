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

var (
	ErrTokenFromToken = errors.New("API tokens and apps are managed only in the web app while signed in; a request with a bearer token can't change them")
	ErrAppToken       = errors.New("an app's token works only on /api/v1")
	ErrScopesLost     = errors.New("this cluster's User CRD is older than hatch and can't keep an app's permissions; ask your administrator to apply the CRD, as hatch's upgrade guide says")
)

// TokenView is one of the caller's API tokens, without its secret.
type TokenView struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Expired   bool      `json:"expired"`
	// Scopes are what a connected app may do; absent for a token the User made.
	Scopes []workspace.Scope `json:"scopes,omitempty"`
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
	return TokenView{Name: t.Name, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, Expired: !now.Before(t.ExpiresAt), Scopes: t.Scopes}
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

// RevokeToken revokes a token, and removes the SSH keys of an app's.
func (s *Service) RevokeToken(ctx context.Context, caller workspace.Name, name string) (TokenList, error) {
	return s.revokeToken(ctx, caller, func(t workspace.APIToken) bool { return t.Name == name })
}

func (s *Service) revokeToken(ctx context.Context, caller workspace.Name, match func(workspace.APIToken) bool) (TokenList, error) {
	defer s.lock(caller)()
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return TokenList{}, err
	}
	tokens := sandbox.TokensOf(user)
	i := slices.IndexFunc(tokens, match)
	if i < 0 {
		return TokenList{}, workspace.ErrNoToken
	}
	revoked := tokens[i]
	next, err := workspace.RevokeToken(tokens, revoked.Name)
	if err != nil {
		return TokenList{}, err
	}
	if len(revoked.Scopes) == 0 {
		_, err = s.Fleet.SetAPITokens(ctx, caller, user.ResourceVersion, next)
	} else {
		_, err = s.Fleet.SetTokensAndKeys(ctx, caller, user.ResourceVersion, next, sandbox.KeysOf(user).DisconnectApp(revoked, s.Now()))
	}
	return s.tokenList(next), err
}

// AddApp makes a token with scopes for app.
func (s *Service) AddApp(ctx context.Context, caller workspace.Name, app string, scopes []workspace.Scope) (CreatedToken, error) {
	raw, err := workspace.NewAppToken(rand.Text())
	if err != nil {
		return CreatedToken{}, err
	}
	var made workspace.APIToken
	if err := s.changeTokens(ctx, caller, func(tokens []workspace.APIToken) ([]workspace.APIToken, error) {
		next, t, err := workspace.AddApp(tokens, app, workspace.HashToken(raw), scopes, s.Now())
		made = t
		return next, err
	}); err != nil {
		return CreatedToken{}, err
	}
	return CreatedToken{TokenView: tokenView(made, s.Now()), Token: raw}, nil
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
	saved, err := s.Fleet.SetAPITokens(ctx, caller, user.ResourceVersion, next)
	if err != nil {
		return err
	}
	stored := sandbox.TokensOf(saved)
	if len(stored) != len(next) || !slices.EqualFunc(stored, next, func(a, b workspace.APIToken) bool { return slices.Equal(a.Scopes, b.Scopes) }) {
		_, err = s.Fleet.SetAPITokens(ctx, caller, saved.ResourceVersion, sandbox.TokensOf(user))
		return errors.Join(ErrScopesLost, err)
	}
	return nil
}

func (s *Service) bearerCaller(ctx context.Context, v Verifier, raw string) (workspace.Name, time.Time, error) {
	if !workspace.IsToken(raw) {
		name, token, err := identify(ctx, v, s.Fleet, raw)
		return name, token.Expiry, err
	}
	if workspace.IsAppToken(raw) {
		return "", time.Time{}, fmt.Errorf("%w: %w", auth.ErrInvalidToken, ErrAppToken)
	}
	if !workspace.WellFormed(raw) {
		return "", time.Time{}, fmt.Errorf("%w: %w", auth.ErrInvalidToken, workspace.ErrTokenUnknown)
	}
	name, _, err := s.Fleet.TokenOwner(ctx, workspace.HashToken(raw), s.Now())
	if errors.Is(err, workspace.ErrTokenUnknown) {
		return "", time.Time{}, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
	}
	return name, time.Time{}, err
}

func (s *Service) appCaller(ctx context.Context, raw string) (workspace.Name, workspace.APIToken, error) {
	if !workspace.WellFormed(raw) {
		return "", workspace.APIToken{}, workspace.ErrTokenUnknown
	}
	return s.Fleet.TokenOwner(ctx, workspace.HashToken(raw), s.Now())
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
