package api

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/httpjson"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	appRequestAge  = 10 * time.Minute
	appPoll        = 5 * time.Second
	maxAppRequests = 20_000
	connectPage    = "/connect"
	deviceGrant    = "urn:ietf:params:oauth:grant-type:device_code"
	codeLetters    = "BCDFGHJKLMNPQRSTVWXZ"
	codeHalf       = 4
)

var (
	connectReturn = regexp.MustCompile(`^/connect(\?code=[A-Za-z-]{1,20})?$`)

	ErrNoAppRequest = errors.New("no app is waiting with that code; it may have expired, so start again in the app")
)

// AppRequest is an app that waits for a User to connect it.
type AppRequest struct {
	App       string            `json:"app"`
	Code      string            `json:"code"`
	Scopes    []workspace.Scope `json:"scopes"`
	ExpiresAt time.Time         `json:"expiresAt"`
}

// AppDecision is the User's answer to an AppRequest.
type AppDecision struct {
	Approve bool `json:"approve"`
}

type appState int

const (
	appWaiting appState = iota
	appDeciding
	appDenied
	appApproved
)

type pendingApp struct {
	AppRequest

	state  appState
	polled time.Time
	token  CreatedToken
}

type appRequests struct {
	mu           sync.Mutex
	byDeviceHash map[string]*pendingApp
	byCode       map[string]*pendingApp
}

func (a *appRequests) add(device string, r AppRequest, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byDeviceHash == nil {
		a.byDeviceHash, a.byCode = map[string]*pendingApp{}, map[string]*pendingApp{}
	}
	for hash, p := range a.byDeviceHash {
		if !now.Before(p.ExpiresAt) {
			a.drop(hash)
		}
	}
	if len(a.byDeviceHash) >= maxAppRequests {
		return false
	}
	if a.byCode[r.Code] != nil {
		return false
	}
	p := &pendingApp{AppRequest: r}
	a.byDeviceHash[workspace.HashToken(device)], a.byCode[r.Code] = p, p
	return true
}

func (a *appRequests) drop(hash string) {
	delete(a.byCode, a.byDeviceHash[hash].Code)
	delete(a.byDeviceHash, hash)
}

func (a *appRequests) waiting(code string, now time.Time) (*pendingApp, error) {
	p := a.byCode[code]
	if p == nil || p.state != appWaiting || !now.Before(p.ExpiresAt) {
		return nil, ErrNoAppRequest
	}
	return p, nil
}

func (a *appRequests) find(code string, now time.Time) (AppRequest, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := a.waiting(code, now)
	if err != nil {
		return AppRequest{}, err
	}
	return p.AppRequest, nil
}

func (a *appRequests) decide(code string, now time.Time, approve bool, grant func(AppRequest) (CreatedToken, error)) (AppRequest, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := a.waiting(code, now)
	if err != nil {
		return AppRequest{}, err
	}
	if !approve {
		p.state = appDenied
		return p.AppRequest, nil
	}
	p.state = appDeciding
	a.mu.Unlock()
	token, err := grant(p.AppRequest)
	a.mu.Lock()
	if err != nil {
		p.state = appWaiting
		return AppRequest{}, err
	}
	p.state, p.token = appApproved, token
	return p.AppRequest, nil
}

func (a *appRequests) poll(device, app string, now time.Time) (CreatedToken, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	hash := workspace.HashToken(device)
	p := a.byDeviceHash[hash]
	switch {
	case p == nil || p.App != app:
		return CreatedToken{}, "invalid_grant"
	case p.state == appApproved:
		a.drop(hash)
		return p.token, ""
	case p.state == appDenied:
		a.drop(hash)
		return CreatedToken{}, "access_denied"
	case !now.Before(p.ExpiresAt):
		return CreatedToken{}, "expired_token"
	case now.Sub(p.polled) < appPoll-time.Second:
		p.polled = now
		return CreatedToken{}, "slow_down"
	}
	p.polled = now
	return CreatedToken{}, "authorization_pending"
}

func userCode() (string, error) {
	var b strings.Builder
	for i := range 2 * codeHalf {
		if i == codeHalf {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeLetters))))
		if err != nil {
			return "", err
		}
		b.WriteByte(codeLetters[n.Int64()])
	}
	return b.String(), nil
}

func normalizeCode(raw string) string {
	letters := strings.Map(func(r rune) rune {
		if strings.ContainsRune(codeLetters, r) {
			return r
		}
		return -1
	}, strings.ToUpper(raw))
	if len(letters) != 2*codeHalf {
		return ""
	}
	return letters[:codeHalf] + "-" + letters[codeHalf:]
}

// DeviceCode answers an app that asks to be connected, as RFC 8628 says.
type DeviceCode struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// AppToken answers an app the User connected.
type AppToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope"`
}

func (s *webServer) connectRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/connect/device", s.connectDevice)
	mux.HandleFunc("POST /api/v1/connect/token", s.connectToken)
	mux.Handle("GET /api/connect/{code}", s.signedIn(func(w http.ResponseWriter, r *http.Request, _ workspace.Name) {
		found, err := s.apps.find(normalizeCode(r.PathValue("code")), s.service.Now())
		s.respond(w, http.StatusOK, found, err)
	}))
	mux.Handle("POST /api/connect/{code}", s.signedIn(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in AppDecision
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"approve": true} or {"approve": false}: %v`, err))
			return
		}
		decided, err := s.apps.decide(normalizeCode(r.PathValue("code")), s.service.Now(), in.Approve, func(asked AppRequest) (CreatedToken, error) {
			return s.service.AddApp(r.Context(), user, asked.App, asked.Scopes)
		})
		if err == nil {
			s.log.Info("app request decided", "audit", true, "user", string(user), "app", decided.App, "scopes", decided.Scopes, "approved", in.Approve)
		}
		s.respond(w, http.StatusOK, decided, err)
	}))
}

func (s *webServer) connectDevice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	app, err := workspace.ParseAppName(r.PostFormValue("client_id"))
	if err != nil {
		writeOAuthError(w, "invalid_client", err.Error())
		return
	}
	scopes, err := workspace.ParseScopes(r.PostFormValue("scope"))
	if err != nil {
		writeOAuthError(w, "invalid_scope", err.Error())
		return
	}
	code, err := userCode()
	if err != nil {
		s.log.Error("couldn't make an app's code", "err", err)
		writeJSONError(w, http.StatusInternalServerError, "hatch couldn't make a code; try again later")
		return
	}
	device, now := rand.Text(), s.service.Now()
	if !s.apps.add(device, AppRequest{App: app, Code: code, Scopes: scopes, ExpiresAt: now.Add(appRequestAge)}, now) {
		writeJSONError(w, http.StatusTooManyRequests, "too many apps are waiting to be connected; try again in a few minutes")
		return
	}
	page := strings.TrimSuffix(s.redirect, callbackPath) + connectPage
	httpjson.Write(w, http.StatusOK, DeviceCode{
		DeviceCode: device, UserCode: code,
		VerificationURI: page, VerificationURIComplete: page + "?" + url.Values{"code": {code}}.Encode(),
		ExpiresIn: int(appRequestAge.Seconds()), Interval: int(appPoll.Seconds()),
	})
}

func (s *webServer) connectToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.PostFormValue("grant_type") != deviceGrant {
		writeOAuthError(w, "unsupported_grant_type", "grant_type must be "+deviceGrant)
		return
	}
	now := s.service.Now()
	token, refused := s.apps.poll(r.PostFormValue("device_code"), r.PostFormValue("client_id"), now)
	if refused != "" {
		writeOAuthError(w, refused, map[string]string{
			"invalid_grant":         "hatch doesn't know this device_code for this client_id, or already answered it; start again",
			"access_denied":         "the user refused to connect the app",
			"expired_token":         "nobody approved the app in time; start again",
			"slow_down":             fmt.Sprintf("ask once every %s", appPoll),
			"authorization_pending": "the user hasn't approved the app yet",
		}[refused])
		return
	}
	scopes := make([]string, 0, len(token.Scopes))
	for _, scope := range token.Scopes {
		scopes = append(scopes, string(scope))
	}
	httpjson.Write(w, http.StatusOK, AppToken{AccessToken: token.Token, TokenType: "Bearer", ExpiresIn: int(token.ExpiresAt.Sub(now).Seconds()), Scope: strings.Join(scopes, " ")})
}

func writeOAuthError(w http.ResponseWriter, code, description string) {
	httpjson.Write(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
}
