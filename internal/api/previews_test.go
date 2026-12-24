package api_test

import (
	"context"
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
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/tunnel"
)

const (
	previewDomain    = "preview.test"
	previewTicketAge = time.Minute
)

type previewHarness struct {
	*webHarness

	origin string
	host   string
	seen   chan *http.Request
}

func newPreviewHarness(t *testing.T) *previewHarness {
	t.Helper()
	h := &previewHarness{webHarness: newWebHarness(t, webSecret), seen: make(chan *http.Request, 16)}
	h.service.Config.Previews = control.Previews{Domain: previewDomain}
	h.service.Now = h.clock.Now
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.seen <- r
		_, _ = io.WriteString(w, "the app's page")
	}))
	t.Cleanup(app.Close)
	workspace := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(r.Context(), "dev", metav1.GetOptions{})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		login.Bearer(control.SignInToken(sb), tunnel.Handler()).ServeHTTP(w, r)
	}))
	t.Cleanup(workspace.Close)
	h.dialDesktop = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "10.0.0.9:8224" {
			t.Errorf("a preview dialed %s, want the pod's 8224", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, workspace.Listener.Addr().String())
	}
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	base, err := url.Parse(h.url)
	if err != nil {
		t.Fatal(err)
	}
	h.host = strings.TrimPrefix(app.URL, "http://127.0.0.1:") + "-dev." + previewDomain + ":" + base.Port()
	h.origin = "http://" + h.host
	return h
}

func (h *previewHarness) visitor(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	target := strings.TrimPrefix(h.url, "http://")
	return &http.Client{Jar: jar, Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, _, _ := net.SplitHostPort(addr); strings.HasSuffix(host, "."+previewDomain) {
			addr = target
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
}

func (h *previewHarness) get(t *testing.T, c *http.Client, to string, header ...string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, to, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body), resp.Header
}

var navigation = []string{"Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}

func (h *previewHarness) signedIn(t *testing.T, subject string) *http.Client {
	t.Helper()
	c := h.visitor(t)
	(&browser{t: t, base: h.url, client: &http.Client{Jar: c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}).signIn(subject)
	return c
}

func TestAPreviewOpensForItsSignedInOwnerOnly(t *testing.T) {
	h := newPreviewHarness(t)
	ada := h.signedIn(t, "ada-sub")
	status, body, _ := h.get(t, ada, h.origin+"/page?x=1", append(navigation, "Cookie", "theme=dark")...)
	if status != http.StatusOK || body != "the app's page" {
		t.Fatalf("ada's preview = %d %q", status, body)
	}
	got := <-h.seen
	port, _, _ := strings.Cut(h.host, "-")
	if got.RequestURI != "/page?x=1" || got.Host != "localhost:"+port || got.Header.Get("X-Forwarded-Host") != h.host {
		t.Errorf("the app saw %s on %s, forwarded for %s", got.RequestURI, got.Host, got.Header.Get("X-Forwarded-Host"))
	}
	if status, _, _ = h.get(t, ada, h.origin+"/asset.js"); status != http.StatusOK {
		t.Errorf("a page's own request: %d", status)
	}
	got = <-h.seen
	if cookies := got.Header.Get("Cookie"); strings.Contains(cookies, "hatch_") {
		t.Errorf("the app got hatch's cookies: %q", cookies)
	}

	if status, body, _ = h.get(t, h.signedIn(t, "bob-sub"), h.origin+"/", navigation...); status != http.StatusNotFound {
		t.Errorf("bob opened ada's preview: %d %q", status, body)
	}
	stranger := h.visitor(t)
	if status, _, _ = h.get(t, stranger, h.origin+"/"); status != http.StatusUnauthorized {
		t.Errorf("a stranger's request: %d, want 401", status)
	}
	stranger.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Path == "/auth/login" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	if status, _, header := h.get(t, stranger, h.origin+"/", navigation...); status != http.StatusFound || !strings.HasPrefix(header.Get("Location"), "/auth/login?return=") {
		t.Errorf("a stranger's visit: %d to %q, want hatch's sign-in", status, header.Get("Location"))
	}
	if len(h.seen) != 0 {
		t.Errorf("the app saw %d requests from others", len(h.seen))
	}
}

func TestAPreviewTicketWorksOnlyInTheBrowserThatAskedAndOnlyBriefly(t *testing.T) {
	h := newPreviewHarness(t)
	ada := h.signedIn(t, "ada-sub")
	var ticket string
	ada.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Path == "/.hatch/preview" {
			ticket = req.URL.String()
			return http.ErrUseLastResponse
		}
		return nil
	}
	h.get(t, ada, h.origin+"/", navigation...)
	if status, _, _ := h.get(t, h.visitor(t), ticket); status != http.StatusForbidden {
		t.Errorf("another browser used ada's ticket: %d", status)
	}
	h.clock.Advance(2 * previewTicketAge)
	if status, _, _ := h.get(t, ada, ticket); status != http.StatusForbidden {
		t.Errorf("an old ticket: %d, want 403", status)
	}
}

func TestAPreviewRefusesOtherOriginsAndTakesATokenInstead(t *testing.T) {
	h := newPreviewHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	token := makeToken(t, ada, `{"name":"bot"}`).Token
	anyone := h.visitor(t)
	if status, body, _ := h.get(t, anyone, h.origin+"/", "X-Hatch-Token", token, "Authorization", "Bearer the-apps-own"); status != http.StatusOK {
		t.Fatalf("with a token: %d %q", status, body)
	}
	got := <-h.seen
	if got.Header.Get("X-Hatch-Token") != "" || got.Header.Get("Authorization") != "Bearer the-apps-own" {
		t.Errorf("the app got headers %v; want its own Authorization and no hatch token", got.Header)
	}
	if status, _, _ := h.get(t, anyone, h.origin+"/", "X-Hatch-Token", "hatch_nope"); status != http.StatusUnauthorized {
		t.Errorf("a bad token: %d", status)
	}
	if status, _, _ := h.get(t, anyone, h.origin+"/", "X-Hatch-Token", token, "Connection", "Upgrade", "Upgrade", "websocket", "Origin", "http://evil.test"); status != http.StatusForbidden {
		t.Errorf("another origin's WebSocket: %d, want 403", status)
	}
	req, _ := http.NewRequest(http.MethodPost, h.origin+"/", strings.NewReader("x"))
	req.Header.Set("X-Hatch-Token", token)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	resp, err := anyone.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("another preview's POST: %d, want 403", resp.StatusCode)
	}
}

func TestAPreviewKeepsTheAppsCookiesAsTheyAreAndDropsHatchs(t *testing.T) {
	h := newPreviewHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	token := makeToken(t, ada, `{"name":"bot"}`).Token
	const app = `a=1; prefs={"theme":"dark"}; name=é; sp=a b`
	if status, body, _ := h.get(t, h.visitor(t), h.origin+"/", "X-Hatch-Token", token, "Cookie", "hatch_preview=x; "+app+"; hatch_preview_state=y"); status != http.StatusOK {
		t.Fatalf("a token's request: %d %s", status, body)
	}
	if got := (<-h.seen).Header.Get("Cookie"); got != app {
		t.Errorf("the app got cookies %q, want %q", got, app)
	}
}

func TestAPagesRequestsLookTheWorkspaceUpOnce(t *testing.T) {
	h := newPreviewHarness(t)
	ada := h.signedIn(t, "ada-sub")
	h.get(t, ada, h.origin+"/", navigation...)
	h.sandbox.ClearActions()
	h.kube.ClearActions()
	for range 10 {
		if status, body, _ := h.get(t, ada, h.origin+"/module.js"); status != http.StatusOK {
			t.Fatalf("a module: %d %s", status, body)
		}
	}
	for _, a := range append(h.sandbox.Actions(), h.kube.Actions()...) {
		t.Errorf("a page's request asked Kubernetes to %s %s", a.GetVerb(), a.GetResource().Resource)
	}
}

func TestOverHTTPSNoOtherHostCanSetTheAppsCookies(t *testing.T) {
	h := newWebHarness(t, webSecret)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	provider := &api.OIDCVerifier{Client: http.DefaultClient, Issuer: h.issuer.URL, Audience: audience}
	server := &api.HTTPServer{
		Resource: "https://hatch.example.com/mcp", Issuer: h.issuer.URL, Verifier: provider, Service: h.service, Log: slog.New(slog.DiscardHandler),
		Web: &api.Web{Dir: dir, ClientID: audience, ClientSecret: []byte(webSecret), Provider: provider, Client: http.DefaultClient},
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://hatch.example.com/auth/login", nil))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-hatch_login" || cookies[0].Path != "/" || !cookies[0].Secure || cookies[0].Domain != "" {
		t.Errorf("signing in set %v; want one secure __Host- cookie", cookies)
	}

	h.service.Config.Previews = control.Previews{Domain: "example.com"}
	if _, err := server.Handler(); err == nil {
		t.Error("the API started with a preview domain that holds its own host")
	}
}

func TestOnlyAVisitWakesASleepingPreview(t *testing.T) {
	h := newPreviewHarness(t)
	ada := h.signedIn(t, "ada-sub")
	h.get(t, ada, h.origin+"/", navigation...)
	sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
	mode := func() agentsv1beta1.SandboxOperatingMode {
		sb, err := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return sb.Spec.OperatingMode
	}
	sb, _ := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
	sb.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	if _, err := sandboxes.Update(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(10 * time.Second)
	if status, body, _ := h.get(t, ada, h.origin+"/poll"); status != http.StatusServiceUnavailable || mode() != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Errorf("a background request: %d %q, workspace %s; want it left asleep", status, body, mode())
	}
	status, _, header := h.get(t, ada, h.origin+"/", navigation...)
	if status != http.StatusServiceUnavailable || header.Get("Refresh") == "" || mode() != agentsv1beta1.SandboxOperatingModeRunning {
		t.Errorf("a visit: %d, refresh %q, workspace %s; want it waking", status, header.Get("Refresh"), mode())
	}
}

func TestAPreviewSaysWhenNothingListens(t *testing.T) {
	h := newPreviewHarness(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	ada := h.browser(t)
	ada.signIn("ada-sub")
	_, rest, _ := strings.Cut(h.host, "-")
	status, body, _ := h.get(t, h.visitor(t), "http://"+port+"-"+rest+"/", "X-Hatch-Token", makeToken(t, ada, `{"name":"bot"}`).Token)
	if status != http.StatusBadGateway || !strings.Contains(body, "nothing listens") {
		t.Errorf("a closed port: %d %q", status, body)
	}
}
