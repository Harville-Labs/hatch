package api_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	kubefake "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/ci"
	"github.com/Harville-Labs/hatch/internal/oidctest"
)

const (
	webSecret = "a-test-client-secret-of-at-least-32-bytes"
	indexHTML = "<!doctype html><title>hatch</title>"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// webHarness serves the API with the web app on, signing in through a test
// issuer that maps ada-sub to ada and bob-sub to bob. carol has no spec.oidc.
// A second test issuer stands in for a CI platform, whose tokens for the
// repository acme/app on refs/heads/main act as ada.
type webHarness struct {
	url      string
	issuer   *oidctest.Issuer
	ciIssuer *oidctest.Issuer
	clock    *fakeClock
	kube     *kubefake.Clientset
	sandbox  *fake.Clientset
	service  *api.Service
	logs     *lockedBuffer
	// dialDesktop stands in for the network to desktop sidecars.
	dialDesktop func(ctx context.Context, network, addr string) (net.Conn, error)
}

// lockedBuffer collects the server's log at debug level.
type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newWebHarness(t *testing.T, secret string) *webHarness {
	t.Helper()
	h := &webHarness{dialDesktop: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no desktop in this test")
	}}
	clock := &fakeClock{now: time.Now()}
	var issuer *oidctest.Issuer
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { issuer.Handler().ServeHTTP(w, r) }))
	t.Cleanup(idp.Close)
	issuer, err := oidctest.New(idp.URL)
	if err != nil {
		t.Fatal(err)
	}
	issuer.Clients[audience] = secret
	issuer.Now = clock.Now
	var ciIssuer *oidctest.Issuer
	ciIdp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ciIssuer.Handler().ServeHTTP(w, r) }))
	t.Cleanup(ciIdp.Close)
	if ciIssuer, err = oidctest.New(ciIdp.URL); err != nil {
		t.Fatal(err)
	}
	ciIssuer.Now = clock.Now

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "_app", "immutable"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"index.html": indexHTML, "_app/immutable/app.js": "console.log(1)"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	service, sandboxes, kube := newService(t,
		withOIDC(newUser("ada", 2, "4"), idp.URL, "ada-sub"),
		withOIDC(newUser("bob", 3, "8"), idp.URL, "bob-sub"),
		newUser("carol", 1, "1"))
	var handler http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	provider := &api.OIDCVerifier{Client: idp.Client(), Issuer: idp.URL, Audience: audience, Now: clock.Now}
	logs := &lockedBuffer{}
	server := &api.HTTPServer{
		Resource: srv.URL + "/mcp",
		Issuer:   idp.URL,
		Verifier: provider,
		Service:  service,
		Version:  "test",
		Log:      slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Web: &api.Web{Dir: dir, ClientID: audience, ClientSecret: []byte(secret), Provider: provider, Client: idp.Client(),
			DialDesktop: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return h.dialDesktop(ctx, network, addr)
			}},
	}
	server.Web.CI = api.NewFederation(ciIdp.Client(), srv.URL, []ci.Rule{
		{Issuer: ciIdp.URL, Claims: map[string]string{"repository": "acme/app", "ref": "refs/heads/main"}, User: "ada"},
	})
	if handler, err = server.Handler(); err != nil {
		t.Fatal(err)
	}
	h.ciIssuer = ciIssuer
	h.url, h.issuer, h.clock, h.kube, h.sandbox, h.service, h.logs = srv.URL, issuer, clock, kube, sandboxes, service, logs
	return h
}

// browser keeps cookies and stops at every redirect, so each step of the
// sign-in is visible.
type browser struct {
	t      *testing.T
	base   string
	client *http.Client
}

func (h *webHarness) browser(t *testing.T) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, base: h.url, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// signIn signs in as subject at the test issuer and returns where the app
// sent the browser afterwards.
func (b *browser) signIn(subject string) string {
	b.t.Helper()
	authorize := b.redirect(b.base + "/auth/login")
	callback := b.redirect(authorize + "&subject=" + url.QueryEscape(subject))
	return b.redirect(callback)
}

func (b *browser) redirect(u string) string {
	b.t.Helper()
	resp, err := b.client.Get(u)
	if err != nil {
		b.t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		b.t.Fatalf("GET %s: status %d, want a redirect", u, resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// do sends a request with the browser's cookies and returns the status, the
// body and the answer's headers.
func (b *browser) do(method, path, body string, header ...string) (int, string, http.Header) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.base+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return resp.StatusCode, string(data), resp.Header
}

func (b *browser) cookie(name string) string {
	b.t.Helper()
	u, _ := url.Parse(b.base)
	for _, c := range b.client.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func (b *browser) setCookie(name, value string) {
	u, _ := url.Parse(b.base)
	b.client.Jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}
