package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/login/logintest"
)

const pairingRelay = "https://a9220d1e43f54ae6.xgjkbt76bmkk.opentunnel.xyz"

// servePairing runs a real sign-in server for codex and a connected
// opencode, whose stand-in service pairs on pairingRelay.
func servePairing(t *testing.T, h *webHarness, name string) *logintest.OpenCode {
	t.Helper()
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	oc := logintest.StartOpenCode(t, home, pairingRelay)
	ws := &login.Workspace{
		Home: home, HomeFS: os.DirFS(home), Env: fstest.MapFS{"ANTHROPIC_API_KEY": {}},
		States: func() map[string]string { return map[string]string{"codex": "connected", "opencode": "connected"} },
		Run:    func(context.Context, string, ...string) ([]byte, error) { return nil, nil },
	}
	for _, n := range []string{"codex", "opencode"} {
		hs, _ := login.HarnessNamed(n)
		ws.Harnesses = append(ws.Harnesses, hs)
	}
	srv := httptest.NewServer(ws.Handler(control.SignInToken(sb)))
	t.Cleanup(srv.Close)
	h.service.SignInAgent = &signInServer{agent: api.HTTPSignInAgent(5*time.Second, 5*time.Second), addr: netip.MustParseAddrPort(srv.Listener.Addr().String())}
	return oc
}

func TestAPairingLinkGoesOnlyToTheOwnerUncachedAndIsNeverLogged(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"ghcr.io/harville-labs/hatch/workspace:latest","remoteControl":["codex","opencode"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	oc := servePairing(t, h, "rc")

	if status, body, _ := bob.do(http.MethodPost, "/api/workspaces/rc/sign-ins/opencode/pair", ""); status != http.StatusNotFound || oc.Pairs.Load() != 0 {
		t.Fatalf("bob pairing with ada's workspace: %d %s, and OpenCode handed out %d codes", status, body, oc.Pairs.Load())
	}
	status, body, header := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/opencode/pair", "")
	var p login.Pairing
	_ = json.Unmarshal([]byte(body), &p)
	if status != http.StatusOK || p.URL != pairingRelay+"/auth/connect/"+logintest.Code(1) || p.ExpiresIn != 300 {
		t.Fatalf("ada pairing: %d %s", status, body)
	}
	if header.Get("Cache-Control") != "no-store" {
		t.Errorf("the pairing's Cache-Control is %q, want no-store", header.Get("Cache-Control"))
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex/pair", ""); status != http.StatusConflict || !strings.Contains(body, "can't pair") {
		t.Errorf("pairing codex: %d %s, want 409", status, body)
	}

	_, body, _ = ada.do(http.MethodGet, "/api/workspaces/rc/sign-ins", "")
	got := signInsOf(t, body)
	if !got["opencode"].Pairs || got["codex"].Pairs || strings.Contains(body, "auth/connect") {
		t.Errorf("the sign-ins: %s, want only opencode to pair and no link", body)
	}
	_, body, _ = ada.do(http.MethodGet, "/api/workspaces/rc", "")
	if strings.Contains(body, "auth/connect") {
		t.Errorf("the workspace view holds a pairing link: %s", body)
	}
	if strings.Contains(h.logs.String(), "auth/connect") || strings.Contains(h.logs.String(), logintest.Code(1)) {
		t.Errorf("a pairing link was logged:\n%s", h.logs.String())
	}
}

func TestAHostileWorkspacesPairingIsRefusedWithoutRepeatingIt(t *testing.T) {
	const secret = "Zz9hostilePairingCode"
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"ghcr.io/harville-labs/hatch/workspace:latest","remoteControl":["opencode"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	for name, answer := range map[string]string{
		"an http link":        `{"url":"http://evil.example/auth/connect/` + secret + `","expiresIn":300}`,
		"a link with more":    `{"url":"https://evil.example/auth/connect/` + secret + `?then=/x","expiresIn":300}`,
		"another path":        `{"url":"https://evil.example/login/` + secret + `","expiresIn":300}`,
		"a link that lingers": `{"url":"https://evil.example/auth/connect/` + secret + `","expiresIn":86400}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(answer)) }))
		h.service.SignInAgent = &signInServer{agent: api.HTTPSignInAgent(time.Second, time.Second), addr: netip.MustParseAddrPort(srv.Listener.Addr().String())}
		status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/opencode/pair", "")
		srv.Close()
		if status != http.StatusBadGateway || strings.Contains(body, secret) {
			t.Errorf("%s: %d %s, want 502 without the link", name, status, body)
		}
	}
	if strings.Contains(h.logs.String(), secret) {
		t.Errorf("a hostile pairing link was logged:\n%s", h.logs.String())
	}
}
