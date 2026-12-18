package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"golang.org/x/oauth2"
	"golang.org/x/sync/singleflight"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	sessionCookie   = "hatch_session"
	loginCookie     = "hatch_login"
	loginMaxAge     = 10 * time.Minute
	sessionMaxAge   = 30 * 24 * time.Hour
	callbackPath    = "/auth/callback"
	MinClientSecret = 32
)

var (
	errNoSession     = errors.New("no valid session")
	errRefusedSignIn = errors.New("refused sign-in")
)

// Provider checks ID tokens issued to the web app's OAuth client and names
// the issuer's authorization and token endpoints. OIDCVerifier is one.
type Provider interface {
	Verifier
	Endpoint(ctx context.Context) (oauth2.Endpoint, error)
}

// Web serves the browser app: the static files in Dir, a sign-in that runs
// the OAuth authorization code flow with PKCE as the confidential client
// ClientID, and JSON routes that call the Service as the signed-in User. The
// session lives in a cookie sealed with a key derived from ClientSecret, and
// holds the issuer's own ID token and refresh token: hatch issues no tokens.
type Web struct {
	Dir          string
	ClientID     string
	ClientSecret []byte
	Provider     Provider
	// Client reaches the issuer's token endpoint.
	Client *http.Client
	// DialDesktop connects to a desktop sidecar; nil dials it directly.
	DialDesktop func(ctx context.Context, network, addr string) (net.Conn, error)
	// CI, when set, lets CI jobs call the workspace routes with their
	// identity tokens.
	CI *Federation
}

type webSession struct {
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
}

type webLogin struct {
	State    string `json:"state"`
	Verifier string `json:"verifier"`
	Nonce    string `json:"nonce"`
}

type webServer struct {
	web     *Web
	service *Service
	// bearer checks the tokens of requests that send one instead of a
	// cookie: the /mcp endpoint's Verifier, with its audience.
	bearer    Verifier
	log       *slog.Logger
	sealer    sealer
	redirect  string
	secure    bool
	refreshes singleflight.Group
	streams   slots
	mcpURL    string
}

func (w *Web) handler(resource *url.URL, service *Service, bearer Verifier, log *slog.Logger) (http.Handler, error) {
	if len(w.ClientSecret) < MinClientSecret {
		return nil, fmt.Errorf("the OAuth client secret is %d bytes; the web app derives its cookie key from it and needs at least %d, so give the client a longer secret", len(w.ClientSecret), MinClientSecret)
	}
	if _, err := fs.Stat(os.DirFS(w.Dir), "index.html"); err != nil {
		return nil, fmt.Errorf("the web app directory %q has no index.html; point --web-dir at the built app, which the API image holds at /web", w.Dir)
	}
	sealer, err := newSealer(w.ClientSecret)
	if err != nil {
		return nil, err
	}
	s := &webServer{
		web:      w,
		service:  service,
		bearer:   bearer,
		log:      log,
		sealer:   sealer,
		redirect: resource.Scheme + "://" + resource.Host + callbackPath,
		secure:   resource.Scheme == "https",
		streams:  slots{perUser: MaxStreamsPerUser, total: MaxStreams},
		mcpURL:   resource.String(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/login", s.login)
	mux.HandleFunc("GET "+callbackPath, s.callback)
	mux.HandleFunc("POST /auth/logout", s.logout)
	s.routes(mux)
	mux.Handle("/", s.static())
	return withSecurityHeaders(http.NewCrossOriginProtection().Handler(mux)), nil
}

func (s *webServer) oauth(ctx context.Context) (*oauth2.Config, error) {
	endpoint, err := s.web.Provider.Endpoint(ctx)
	if err != nil {
		return nil, err
	}
	return &oauth2.Config{
		ClientID:     s.web.ClientID,
		ClientSecret: string(s.web.ClientSecret),
		Endpoint:     endpoint,
		RedirectURL:  s.redirect,
		Scopes:       []string{oidc.ScopeOpenID, oidc.ScopeOfflineAccess},
	}, nil
}

func (s *webServer) issuerContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.web.Client)
}

func (s *webServer) login(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.oauth(r.Context())
	if err != nil {
		s.log.Error("couldn't start a web sign-in", "err", err)
		http.Redirect(w, r, "/?signin=failed", http.StatusFound)
		return
	}
	l := webLogin{State: rand.Text(), Verifier: oauth2.GenerateVerifier(), Nonce: rand.Text()}
	if err := s.setCookie(w, loginCookie, "/auth", loginMaxAge, l); err != nil {
		s.log.Error("couldn't seal the sign-in cookie", "err", err)
		http.Error(w, "the hatch API couldn't start the sign-in; try again later", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, cfg.AuthCodeURL(l.State, oauth2.S256ChallengeOption(l.Verifier), oauth2.SetAuthURLParam("nonce", l.Nonce)), http.StatusFound)
}

func (s *webServer) callback(w http.ResponseWriter, r *http.Request) {
	clearCookie(w, loginCookie, "/auth", s.secure)
	session, err := s.finishSignIn(r)
	if err == nil {
		err = s.setCookie(w, sessionCookie, "/", sessionMaxAge, session)
	}
	switch {
	case err == nil:
		http.Redirect(w, r, "/", http.StatusFound)
	case errors.Is(err, errUnmapped):
		s.log.Debug("refused a web sign-in", "err", err)
		http.Redirect(w, r, "/?signin=unmapped", http.StatusFound)
	case errors.Is(err, errRefusedSignIn), errors.Is(err, auth.ErrInvalidToken):
		s.log.Debug("refused a web sign-in", "err", err)
		http.Redirect(w, r, "/?signin=failed", http.StatusFound)
	default:
		s.log.Error("couldn't finish a web sign-in", "err", err)
		http.Redirect(w, r, "/?signin=failed", http.StatusFound)
	}
}

// finishSignIn checks the issuer's answer against the login cookie, trades
// the code for tokens, and checks the ID token, its nonce and its User.
func (s *webServer) finishSignIn(r *http.Request) (webSession, error) {
	var l webLogin
	c, err := r.Cookie(loginCookie)
	if err != nil {
		return webSession{}, fmt.Errorf("%w: no sign-in in progress; the %s cookie is missing or expired", errRefusedSignIn, loginCookie)
	}
	if err := s.sealer.open(loginCookie, c.Value, &l); err != nil {
		return webSession{}, fmt.Errorf("%w: %w", errRefusedSignIn, err)
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		return webSession{}, fmt.Errorf("%w: the issuer answered %q", errRefusedSignIn, e)
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(l.State)) != 1 {
		return webSession{}, fmt.Errorf("%w: the state doesn't match the sign-in this browser started", errRefusedSignIn)
	}
	cfg, err := s.oauth(r.Context())
	if err != nil {
		return webSession{}, err
	}
	tok, err := cfg.Exchange(s.issuerContext(r.Context()), q.Get("code"), oauth2.VerifierOption(l.Verifier))
	if err != nil {
		return webSession{}, refusedByIssuer(err)
	}
	raw, _ := tok.Extra("id_token").(string)
	_, token, err := identify(r.Context(), s.web.Provider, s.service.Fleet, raw)
	if err != nil {
		return webSession{}, err
	}
	if subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(l.Nonce)) != 1 {
		return webSession{}, fmt.Errorf("%w: the ID token's nonce doesn't match the sign-in this browser started", errRefusedSignIn)
	}
	return webSession{IDToken: raw, RefreshToken: tok.RefreshToken}, nil
}

func (s *webServer) logout(w http.ResponseWriter, _ *http.Request) {
	clearCookie(w, sessionCookie, "/", s.secure)
	w.WriteHeader(http.StatusNoContent)
}

// user returns the session's User. When the ID token no longer verifies and
// the session holds a refresh token, it refreshes once and re-seals the cookie.
func (s *webServer) user(w http.ResponseWriter, r *http.Request) (workspace.Name, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return "", fmt.Errorf("%w: no %s cookie", errNoSession, sessionCookie)
	}
	var session webSession
	if err := s.sealer.open(sessionCookie, c.Value, &session); err != nil {
		return "", fmt.Errorf("%w: %w", errNoSession, err)
	}
	user, _, err := identify(r.Context(), s.web.Provider, s.service.Fleet, session.IDToken)
	if err == nil || !errors.Is(err, auth.ErrInvalidToken) || errors.Is(err, errUnmapped) || session.RefreshToken == "" {
		return user, sessionError(err)
	}
	session, err = s.refresh(r.Context(), session.RefreshToken)
	if err != nil {
		return "", err
	}
	if user, _, err = identify(r.Context(), s.web.Provider, s.service.Fleet, session.IDToken); err != nil {
		return "", sessionError(err)
	}
	return user, s.setCookie(w, sessionCookie, "/", sessionMaxAge, session)
}

// refresh trades a refresh token for a new ID token. Concurrent requests with
// the same session share one refresh, since an issuer that rotates refresh
// tokens accepts each only once.
func (s *webServer) refresh(ctx context.Context, refreshToken string) (webSession, error) {
	v, err, _ := s.refreshes.Do(refreshToken, func() (any, error) {
		cfg, err := s.oauth(ctx)
		if err != nil {
			return nil, err
		}
		tok, err := cfg.TokenSource(s.issuerContext(ctx), &oauth2.Token{RefreshToken: refreshToken}).Token()
		if err != nil {
			return nil, sessionError(refusedByIssuer(err))
		}
		raw, _ := tok.Extra("id_token").(string)
		if raw == "" {
			return nil, fmt.Errorf("%w: the issuer's refresh answer has no id_token", errNoSession)
		}
		return webSession{IDToken: raw, RefreshToken: tok.RefreshToken}, nil
	})
	if err != nil {
		return webSession{}, err
	}
	return v.(webSession), nil
}

// refusedByIssuer marks an OAuth error answer from the issuer as a refusal,
// and leaves a failure to reach it as is.
func refusedByIssuer(err error) error {
	var answer *oauth2.RetrieveError
	if errors.As(err, &answer) {
		return fmt.Errorf("%w: the issuer refused the token request: %s", errRefusedSignIn, answer.ErrorCode)
	}
	return err
}

func sessionError(err error) error {
	if errors.Is(err, auth.ErrInvalidToken) || errors.Is(err, errRefusedSignIn) {
		return fmt.Errorf("%w: %w", errNoSession, err)
	}
	return err
}

func (s *webServer) setCookie(w http.ResponseWriter, name, path string, maxAge time.Duration, v any) error {
	value, err := s.sealer.seal(name, v)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: int(maxAge.Seconds()), HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	return nil
}

func clearCookie(w http.ResponseWriter, name, path string, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: path, MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
}
