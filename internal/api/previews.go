package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/tunnel"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	previewTokenHeader = "X-Hatch-Token"
	previewAuthorize   = "/preview"
	previewReturn      = "/.hatch/preview"

	previewSession   = "hatch_preview"
	previewState     = "hatch_preview_state"
	previewMaxAge    = 12 * time.Hour
	previewTicketAge = time.Minute

	maxPreviewsPerUser = 128
	maxPreviews        = 1024

	maxPreviewHeader  = 64 << 10
	previewTargetAge  = 5 * time.Second
	maxPreviewTargets = 1024
)

var (
	errPreviewSignIn = errors.New("sign in to hatch to open this preview")
	errPreviewAsleep = errors.New("the workspace is asleep; open the preview in a browser tab, or call it with an API token, to wake it")
	errPreviewWaking = errors.New("the workspace is starting; try again in a few seconds")
)

type previewGrant struct {
	User    workspace.Name `json:"user"`
	Host    string         `json:"host"`
	State   string         `json:"state,omitempty"`
	Expires time.Time      `json:"expires"`
}

type previewServer struct {
	web        *webServer
	appURL     string
	proxy      *httputil.ReverseProxy
	streams    slots
	crossCheck *http.CrossOriginProtection

	mu    sync.Mutex
	found map[previewOwner]*foundEndpoint
}

type previewOwner struct{ user, workspace workspace.Name }

type foundEndpoint struct {
	mu    sync.Mutex
	at    endpoint
	until time.Time
}

type previewTarget struct {
	endpoint

	owner previewOwner
	port  int
}

type previewTargetKey struct{}

func (s *webServer) previews(appURL string) http.Handler {
	p := &previewServer{web: s, appURL: appURL, streams: slots{perUser: maxPreviewsPerUser, total: maxPreviews}, crossCheck: http.NewCrossOriginProtection()}
	p.proxy = &httputil.ReverseProxy{
		Rewrite: p.rewrite,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				t, ok := ctx.Value(previewTargetKey{}).(previewTarget)
				if !ok {
					return nil, errors.New("a preview was dialed without its workspace")
				}
				return tunnel.Dial(ctx, s.web.DialWorkspace, t.addr.String(), t.token, t.port)
			},
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: maxPreviewHeader,
		},
		FlushInterval: -1,
		ErrorHandler:  p.failed,
	}
	return http.HandlerFunc(p.serve)
}

func hostOf(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		return host
	}
	return r.Host
}

func (p *previewServer) serve(w http.ResponseWriter, r *http.Request) {
	preview, err := p.web.service.Config.Previews.Parse(hostOf(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if r.URL.Path == previewReturn {
		p.finish(w, r)
		return
	}
	if err := p.crossCheck.Check(r); err != nil || isWebSocket(r) && r.Header.Get("Origin") != "" && !sameOrigin(r) {
		http.Error(w, "a preview takes changes and WebSockets only from its own pages", http.StatusForbidden)
		return
	}
	user, byToken, err := p.user(r)
	navigates := r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
	if err != nil {
		if navigates {
			p.signIn(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	release, ok := p.streams.acquire(user)
	if !ok {
		http.Error(w, "you have too many preview requests open", http.StatusTooManyRequests)
		return
	}
	defer release()
	target, err := p.target(r.Context(), user, preview, navigates || byToken)
	if err != nil {
		p.explain(w, r, err, navigates)
		return
	}
	p.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), previewTargetKey{}, target)))
}

func (p *previewServer) user(r *http.Request) (workspace.Name, bool, error) {
	if raw := r.Header.Get(previewTokenHeader); raw != "" {
		user, _, err := p.web.service.bearerCaller(r.Context(), p.web.bearer, raw)
		if err != nil {
			p.web.service.Metrics.refusedToken(err)
			return "", false, fmt.Errorf("the %s header holds no valid hatch token", previewTokenHeader)
		}
		return user, true, nil
	}
	c, err := r.Cookie(p.web.cookieName(previewSession))
	if err != nil {
		return "", false, errPreviewSignIn
	}
	var g previewGrant
	if err := p.web.sealer.open(previewSession, c.Value, &g); err != nil || !strings.EqualFold(g.Host, r.Host) || p.web.service.Now().After(g.Expires) {
		return "", false, errPreviewSignIn
	}
	return g.User, false, nil
}

func (p *previewServer) target(ctx context.Context, user workspace.Name, preview control.Preview, mayWake bool) (previewTarget, error) {
	owner := previewOwner{user, preview.Workspace}
	f := p.endpointOf(owner)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !p.web.service.Now().Before(f.until) {
		at, err := p.find(ctx, owner, mayWake)
		if err != nil {
			return previewTarget{}, err
		}
		f.at, f.until = at, p.web.service.Now().Add(previewTargetAge)
	}
	return previewTarget{endpoint: f.at, owner: owner, port: preview.Port}, nil
}

func (p *previewServer) endpointOf(owner previewOwner) *foundEndpoint {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, ok := p.found[owner]
	if !ok {
		if p.found == nil || len(p.found) >= maxPreviewTargets {
			p.found = map[previewOwner]*foundEndpoint{}
		}
		f = &foundEndpoint{}
		p.found[owner] = f
	}
	return f
}

func (p *previewServer) forget(owner previewOwner) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.found, owner)
}

func (p *previewServer) find(ctx context.Context, owner previewOwner, mayWake bool) (endpoint, error) {
	s := p.web.service
	sb, err := s.owned(ctx, owner.user, string(owner.workspace))
	if err != nil {
		return endpoint{}, err
	}
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
		if !mayWake {
			return endpoint{}, errPreviewAsleep
		}
		if _, err := (taskBackend{s: s, caller: owner.user}).wake(ctx, owner.workspace); err != nil {
			return endpoint{}, err
		}
		return endpoint{}, errPreviewWaking
	}
	token := control.SignInToken(sb)
	if token == "" {
		return endpoint{}, tunnel.ErrNoServer
	}
	ip, err := s.Fleet.PodIP(ctx, sb)
	if errors.Is(err, sandbox.ErrNoPod) || err == nil && !ip.IsValid() {
		return endpoint{}, errPreviewWaking
	}
	if err != nil {
		return endpoint{}, err
	}
	return endpoint{netip.AddrPortFrom(ip, login.Port), token}, nil
}

func (p *previewServer) rewrite(r *httputil.ProxyRequest) {
	t, _ := r.In.Context().Value(previewTargetKey{}).(previewTarget)
	local := net.JoinHostPort("localhost", strconv.Itoa(t.port))
	r.Out.URL.Scheme, r.Out.URL.Host = "http", net.JoinHostPort(t.addr.Addr().String(), strconv.Itoa(t.port))
	r.Out.Host = local
	r.SetXForwarded()
	r.Out.Header.Set("X-Forwarded-Proto", "http")
	if p.web.secure {
		r.Out.Header.Set("X-Forwarded-Proto", "https")
	}
	if sameOrigin(r.In) {
		r.Out.Header.Set("Origin", "http://"+local)
	}
	r.Out.Header.Del(previewTokenHeader)
	if kept := p.appCookies(r.In.Header.Values("Cookie")); kept != "" {
		r.Out.Header.Set("Cookie", kept)
	} else {
		r.Out.Header.Del("Cookie")
	}
}

func (p *previewServer) appCookies(headers []string) string {
	var kept []string
	for _, header := range headers {
		for part := range strings.SplitSeq(header, ";") {
			part = strings.TrimSpace(part)
			name, _, _ := strings.Cut(part, "=")
			if name = strings.TrimSpace(name); part != "" && name != p.web.cookieName(previewSession) && name != p.web.cookieName(previewState) {
				kept = append(kept, part)
			}
		}
	}
	return strings.Join(kept, "; ")
}

func (p *previewServer) failed(w http.ResponseWriter, r *http.Request, err error) {
	if t, ok := r.Context().Value(previewTargetKey{}).(previewTarget); ok {
		p.forget(t.owner)
	}
	p.explain(w, r, err, r.Header.Get("Sec-Fetch-Mode") == "navigate")
}

func (p *previewServer) explain(w http.ResponseWriter, r *http.Request, err error, navigates bool) {
	status, message := http.StatusBadGateway, "hatch couldn't reach the workspace"
	switch {
	case errors.Is(err, errPreviewWaking), errors.Is(err, errPreviewAsleep):
		status, message = http.StatusServiceUnavailable, err.Error()
	case errors.Is(err, tunnel.ErrRefused):
		message = "nothing listens on that port in the workspace; start the server there, then reload"
	case errors.Is(err, tunnel.ErrNoServer):
		message = "the workspace started before hatch served previews; sleep and wake it, then reload"
	case errors.Is(err, control.ErrQuota):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, workspace.ErrNotFound):
		status, message = http.StatusNotFound, "you have no such workspace"
	case r.Context().Err() == nil:
		p.web.log.Warn("couldn't serve a preview", "err", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	if errors.Is(err, errPreviewWaking) {
		w.Header().Set("Retry-After", "2")
		if navigates {
			w.Header().Set("Refresh", "2")
		}
	}
	http.Error(w, message, status)
}

func (p *previewServer) signIn(w http.ResponseWriter, r *http.Request) {
	state := rand.Text()
	p.setCookie(w, previewState, state, previewTicketAge*10)
	http.Redirect(w, r, p.appURL+previewAuthorize+"?"+url.Values{"host": {r.Host}, "path": {r.URL.RequestURI()}, "state": {state}}.Encode(), http.StatusFound)
}

func (p *previewServer) setCookie(w http.ResponseWriter, name, value string, age time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: p.web.cookieName(name), Value: value, Path: "/", MaxAge: int(age.Seconds()), HttpOnly: true, Secure: p.web.secure, SameSite: http.SameSiteLaxMode})
}

func (p *previewServer) finish(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var g previewGrant
	state, err := r.Cookie(p.web.cookieName(previewState))
	if err != nil || p.web.sealer.open(previewAuthorize, q.Get("ticket"), &g) != nil || !strings.EqualFold(g.Host, r.Host) ||
		p.web.service.Now().After(g.Expires) || subtle.ConstantTimeCompare([]byte(state.Value), []byte(g.State)) != 1 {
		http.Error(w, "this preview link has expired; open the preview's address again", http.StatusForbidden)
		return
	}
	g.State, g.Expires = "", p.web.service.Now().Add(previewMaxAge)
	sealed, err := p.web.sealer.seal(previewSession, g)
	if err != nil {
		http.Error(w, "hatch couldn't start the preview; try again later", http.StatusInternalServerError)
		return
	}
	p.setCookie(w, previewSession, sealed, previewMaxAge)
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, localPath(q.Get("path")), http.StatusFound)
}

func localPath(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n\t") {
		return "/"
	}
	return path
}

func (s *webServer) authorizePreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	host := q.Get("host")
	asked := &url.URL{Host: host}
	app, err := url.Parse(s.redirect)
	if err != nil || asked.Port() != app.Port() {
		http.Error(w, control.ErrPreviewHost.Error(), http.StatusBadRequest)
		return
	}
	preview, err := s.service.Config.Previews.Parse(asked.Hostname())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	user, err := s.user(w, r)
	if errors.Is(err, errNoSession) {
		http.Redirect(w, r, "/auth/login?"+url.Values{"return": {r.URL.RequestURI()}}.Encode(), http.StatusFound)
		return
	}
	if err == nil {
		_, err = s.service.owned(r.Context(), user, string(preview.Workspace))
	}
	if errors.Is(err, workspace.ErrNotFound) {
		http.Error(w, "you have no workspace "+string(preview.Workspace), http.StatusNotFound)
		return
	}
	if err != nil {
		s.log.Error("couldn't authorize a preview", "err", err)
		http.Error(w, "hatch couldn't check your workspaces; try again later", http.StatusBadGateway)
		return
	}
	ticket, err := s.sealer.seal(previewAuthorize, previewGrant{User: user, Host: host, State: q.Get("state"), Expires: s.service.Now().Add(previewTicketAge)})
	if err != nil {
		http.Error(w, "hatch couldn't start the preview; try again later", http.StatusInternalServerError)
		return
	}
	scheme := "http"
	if s.secure {
		scheme = "https"
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, (&url.URL{Scheme: scheme, Host: host, Path: previewReturn, RawQuery: url.Values{"ticket": {ticket}, "path": {q.Get("path")}}.Encode()}).String(), http.StatusFound)
}
