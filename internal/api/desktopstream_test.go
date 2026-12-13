package api_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Harville-Labs/hatch/internal/api"
)

// fakeDesktop is a desktop sidecar that answers /vnc with answer and then
// echoes the stream, recording each request it gets and where it was sent.
type fakeDesktop struct {
	mu       sync.Mutex
	requests []*http.Request
	dialed   []string
}

func (f *fakeDesktop) serve(t *testing.T, h *webHarness, answer string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r)
		f.mu.Unlock()
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString(answer)
		_ = rw.Flush()
		_, _ = io.Copy(conn, rw)
	}))
	t.Cleanup(srv.Close)
	h.dialDesktop = func(ctx context.Context, network, addr string) (net.Conn, error) {
		f.mu.Lock()
		f.dialed = append(f.dialed, addr)
		f.mu.Unlock()
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}
}

const switched = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\nSet-Cookie: hatch_session=stolen\r\n\r\n"

// stream opens a WebSocket handshake to the desktop route with the browser's
// cookies, from origin, and returns the answer.
func (b *browser) stream(path, origin string) *http.Response {
	b.t.Helper()
	req, err := http.NewRequest(http.MethodGet, b.base+path, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func newDesktopWorkspace(t *testing.T, h *webHarness, ada *browser) {
	t.Helper()
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"desk","image":"ghcr.io/harville-labs/hatch/workspace:latest","desktop":true}`)
	startPod(t, h.sandbox, h.kube, "desk", "10.0.0.7")
}

func TestDesktopStreamReachesOnlyTheOwnersDesktopWithNoCredentials(t *testing.T) {
	h := newWebHarness(t, webSecret)
	desktop := &fakeDesktop{}
	desktop.serve(t, h, switched)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	newDesktopWorkspace(t, h, ada)
	origin := h.url

	if resp := bob.stream("/api/workspaces/desk/desktop", origin); resp.StatusCode != http.StatusNotFound {
		t.Errorf("bob's stream of ada's desktop: %d; want 404", resp.StatusCode)
	}
	for name, o := range map[string]string{"no origin": "", "another site": "https://evil.example.com"} {
		if resp := ada.stream("/api/workspaces/desk/desktop", o); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d; want 403", name, resp.StatusCode)
		}
	}
	if status, _, _ := ada.do(http.MethodGet, "/api/workspaces/desk/desktop", "", "Origin", origin); status != http.StatusBadRequest {
		t.Errorf("a plain GET: %d; want 400", status)
	}

	resp := ada.stream("/api/workspaces/desk/desktop", origin)
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("ada's stream: %d; want 101", resp.StatusCode)
	}
	if got := resp.Header.Values("Set-Cookie"); len(got) > 0 {
		t.Errorf("the desktop set a cookie through the API: %v", got)
	}
	conn := resp.Body.(io.ReadWriter)
	if _, err := conn.Write([]byte("RFB 003.008\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || line != "RFB 003.008\n" {
		t.Fatalf("echo through the stream = %q, %v", line, err)
	}

	desktop.mu.Lock()
	defer desktop.mu.Unlock()
	if len(desktop.dialed) != 1 || desktop.dialed[0] != "10.0.0.7:8223" {
		t.Errorf("dialed %v, want only ada's pod on 8223", desktop.dialed)
	}
	got := desktop.requests[0]
	if got.URL.Path != "/vnc" || got.Header.Get("Cookie") != "" || got.Header.Get("Authorization") != "" || got.Header.Get("Origin") != "" {
		t.Errorf("the desktop got %s with headers %v; want /vnc and no cookie, token or origin", got.URL.Path, got.Header)
	}
}

func TestDesktopStreamRefusesAnAnswerThatIsNoWebSocket(t *testing.T) {
	h := newWebHarness(t, webSecret)
	(&fakeDesktop{}).serve(t, h, "HTTP/1.1 200 OK\r\nSet-Cookie: hatch_session=stolen\r\nContent-Length: 2\r\n\r\nhi")
	ada := h.browser(t)
	ada.signIn("ada-sub")
	newDesktopWorkspace(t, h, ada)
	resp := ada.stream("/api/workspaces/desk/desktop", h.url)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadGateway || len(resp.Header.Values("Set-Cookie")) > 0 || strings.Contains(string(body), "hi") {
		t.Errorf("a desktop answering 200: %d %v %s; want 502 with nothing of its answer", resp.StatusCode, resp.Header, body)
	}
}

func TestDesktopStreamsPerUserAreBounded(t *testing.T) {
	h := newWebHarness(t, webSecret)
	(&fakeDesktop{}).serve(t, h, switched)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	newDesktopWorkspace(t, h, ada)
	for i := range api.MaxStreamsPerUser {
		if resp := ada.stream("/api/workspaces/desk/desktop", h.url); resp.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("stream %d: %d; want 101", i+1, resp.StatusCode)
		}
	}
	if resp := ada.stream("/api/workspaces/desk/desktop", h.url); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("one stream over the limit: %d; want 429", resp.StatusCode)
	}
}
