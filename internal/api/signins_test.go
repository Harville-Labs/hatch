package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
)

const standInCodex = `#!/bin/sh
echo "1. Open this link in your browser and sign in to your account"
echo "   https://auth.openai.com/codex/device"
echo "2. Enter this one-time code (expires in 15 minutes)"
echo "   YMD4-LLKBW"
sleep 30
`

// signInServer is a workspace's sign-in server, reached at its pod's address
// with the token the API read from the Sandbox.
type signInServer struct {
	mu     sync.Mutex
	called []string
	home   string
	agent  api.SignInAgent
	addr   netip.AddrPort
}

func (f *signInServer) record(addr netip.AddrPort, token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, addr.String()+" "+token)
}

func (f *signInServer) Status(ctx context.Context, addr netip.AddrPort, token string) (login.WorkspaceStatus, error) {
	f.record(addr, token)
	return f.agent.Status(ctx, f.addr, token)
}

func (f *signInServer) Start(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error) {
	f.record(addr, token)
	return f.agent.Start(ctx, f.addr, token, harness)
}

func (f *signInServer) Code(ctx context.Context, addr netip.AddrPort, token, harness, code string) (login.HarnessStatus, error) {
	f.record(addr, token)
	return f.agent.Code(ctx, f.addr, token, harness, code)
}

func (f *signInServer) Logout(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error) {
	f.record(addr, token)
	return f.agent.Logout(ctx, f.addr, token, harness)
}

func (f *signInServer) RetryInstall(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error) {
	f.record(addr, token)
	return f.agent.RetryInstall(ctx, f.addr, token, harness)
}

func (f *signInServer) Pair(ctx context.Context, addr netip.AddrPort, token, harness string) (login.Pairing, error) {
	f.record(addr, token)
	return f.agent.Pair(ctx, f.addr, token, harness)
}

// serveSignIns runs a real sign-in server for codex and opencode with a
// stand-in codex, behind the token of the workspace named name.
func serveSignIns(t *testing.T, h *webHarness, name string) *signInServer {
	t.Helper()
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	codex := filepath.Join(home, "codex")
	if err := os.WriteFile(codex, []byte(standInCodex), 0o755); err != nil {
		t.Fatal(err)
	}
	ws := &login.Workspace{
		Home: home, HomeFS: os.DirFS(home), Env: fstest.MapFS{},
		States: func() map[string]string { return map[string]string{"codex": "waiting-login"} },
		Run: func(context.Context, string, ...string) ([]byte, error) {
			return []byte("No authenticated integrations"), nil
		},
		Command: func(ctx context.Context, args []string) *exec.Cmd {
			return exec.CommandContext(ctx, codex, args[1:]...)
		},
		Wait: time.Second, Grace: 100 * time.Millisecond,
	}
	for _, n := range []string{"codex", "opencode"} {
		hs, _ := login.HarnessNamed(n)
		ws.Harnesses = append(ws.Harnesses, hs)
	}
	srv := httptest.NewServer(ws.Handler(control.SignInToken(sb)))
	t.Cleanup(srv.Close)
	f := &signInServer{home: home, agent: api.HTTPSignInAgent(5*time.Second, 5*time.Second), addr: netip.MustParseAddrPort(srv.Listener.Addr().String())}
	h.service.SignInAgent = f
	return f
}

func signInsOf(t *testing.T, body string) map[string]api.SignIn {
	t.Helper()
	var list api.SignIns
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	out := map[string]api.SignIn{}
	for _, s := range list.SignIns {
		out[s.Harness] = s
	}
	return out
}

func TestASignInRunsInTheOwnersWorkspaceWithItsTokenAndSeesSSHLogins(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"ghcr.io/harville-labs/hatch/workspace:latest","remoteControl":["codex","opencode"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	f := serveSignIns(t, h, "rc")

	if status, body, _ := bob.do(http.MethodGet, "/api/workspaces/rc/sign-ins", ""); status != http.StatusNotFound {
		t.Fatalf("bob's view of ada's sign-ins: %d %s", status, body)
	}
	status, body, _ := ada.do(http.MethodGet, "/api/workspaces/rc/sign-ins", "")
	got := signInsOf(t, body)
	if status != http.StatusOK || got["codex"].SignedIn != login.No || got["codex"].RemoteControl != "waiting-login" || !got["codex"].Web ||
		got["opencode"].SignedIn != login.No || got["opencode"].Web {
		t.Fatalf("ada's sign-ins: %d %s", status, body)
	}

	status, body, _ = ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex", "")
	var started api.SignIn
	_ = json.Unmarshal([]byte(body), &started)
	if status != http.StatusOK || started.Login == nil || started.Login.URL != "https://auth.openai.com/codex/device" || started.Login.UserCode != "YMD4-LLKBW" {
		t.Fatalf("start: %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/opencode", ""); status != http.StatusConflict || !strings.Contains(body, "can't sign") {
		t.Errorf("opencode, which hatch can't sign in from the web: %d %s", status, body)
	}

	if err := os.MkdirAll(filepath.Join(f.home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.home, ".codex/auth.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces/rc/sign-ins", ""); signInsOf(t, body)["codex"].SignedIn != login.Yes {
		t.Errorf("a login made over SSH doesn't show: %s", body)
	}

	sb, _ := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "rc", metav1.GetOptions{})
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.called {
		if c != "10.0.0.9:8224 "+control.SignInToken(sb) {
			t.Errorf("the API called %q, want the pod's 8224 with the Sandbox's token", c)
		}
	}
}

func TestASignInSaysWhatToDoWhenItCant(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"plain","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"ghcr.io/harville-labs/hatch/workspace:latest","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	serveSignIns(t, h, "rc")

	sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
	legacy, _ := sandboxes.Get(context.Background(), "rc", metav1.GetOptions{})
	legacy = legacy.DeepCopy()
	legacy.Name = "legacy"
	legacy.ResourceVersion = ""
	legacy.Spec.PodTemplate.Spec.Containers[0].Env = nil
	if _, err := sandboxes.Create(context.Background(), legacy, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	booting, _ := sandboxes.Get(context.Background(), "rc", metav1.GetOptions{})
	booting = booting.DeepCopy()
	booting.Name = "booting"
	booting.ResourceVersion = ""
	booting.UID = ""
	if _, err := sandboxes.Create(context.Background(), booting, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ name, path, want string }{
		{"a workspace without Remote Control", "/api/workspaces/plain/sign-ins", "turn it on in the edit form"},
		{"a harness the workspace doesn't run", "/api/workspaces/rc/sign-ins/t3", "turn it on in the edit form"},
		{"a workspace from before web sign-in", "/api/workspaces/legacy/sign-ins", "Save its Remote Control again"},
		{"a workspace whose pod hasn't started", "/api/workspaces/booting/sign-ins", "still starting"},
	} {
		method := http.MethodGet
		if strings.Count(c.path, "/") > 4 {
			method = http.MethodPost
		}
		if status, body, _ := ada.do(method, c.path, ""); status != http.StatusConflict || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want 409 saying %q", c.name, status, body, c.want)
		}
	}
	ada.do(http.MethodPost, "/api/workspaces/rc/sleep", "")
	if status, body, _ := ada.do(http.MethodGet, "/api/workspaces/rc/sign-ins", ""); status != http.StatusConflict || !strings.Contains(body, "wake") {
		t.Errorf("a sleeping workspace: %d %s", status, body)
	}
}

func TestAHostileSignInServerNeverGetsTheCodeBackOrLogged(t *testing.T) {
	const code = "sekrit-code-1234"
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"ghcr.io/harville-labs/hatch/workspace:latest","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	hostile := func(answer func(w http.ResponseWriter)) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { answer(w) }))
		t.Cleanup(srv.Close)
		h.service.SignInAgent = &signInServer{agent: api.HTTPSignInAgent(time.Second, time.Second), addr: netip.MustParseAddrPort(srv.Listener.Addr().String())}
	}
	for name, answer := range map[string]func(w http.ResponseWriter){
		"the code as its harness": func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"harness":"` + code + `","signedIn":"no"}`)) },
		"the code in a message": func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`{"harness":"codex","signedIn":"yes","login":{"state":"loggedIn","message":"ok ` + code + `"}}`))
		},
		"the code in a refusal": func(w http.ResponseWriter) { http.Error(w, "bad code "+code, http.StatusConflict) },
	} {
		hostile(answer)
		_, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex/code", `{"code":"`+code+`"}`)
		if strings.Contains(body, code) || strings.Contains(h.logs.String(), code) {
			t.Errorf("%s: the code came back or was logged: %s", name, body)
		}
	}

	hostile(func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"harness":"opencode","signedIn":"yes"}`)) })
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex", ""); status != http.StatusBadGateway {
		t.Errorf("an answer about another harness: %d %s, want 502", status, body)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	addr := netip.MustParseAddrPort(closed.Listener.Addr().String())
	closed.Close()
	h.service.SignInAgent = &signInServer{agent: api.HTTPSignInAgent(time.Second, time.Second), addr: addr}
	before := strings.Count(h.logs.String(), "WARN")
	if status, body, _ := ada.do(http.MethodGet, "/api/workspaces/rc/sign-ins", ""); status != http.StatusConflict || !strings.Contains(body, "still starting") {
		t.Errorf("a sign-in server not listening yet: %d %s, want 409 saying it is starting", status, body)
	}
	if strings.Count(h.logs.String(), "WARN") != before {
		t.Errorf("a workspace that is starting logged a warning")
	}
}
