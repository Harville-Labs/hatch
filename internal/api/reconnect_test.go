package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
)

const workspaceImage = "ghcr.io/harville-labs/hatch/workspace:latest"

func signInTokenOf(t *testing.T, h *webHarness, name string) string {
	t.Helper()
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return control.SignInToken(sb)
}

func setReady(t *testing.T, h *webHarness, name string, status metav1.ConditionStatus, reason string) {
	t.Helper()
	sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
	sb, err := sandboxes.Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionReady), Status: status, Reason: reason}}
	if _, err := sandboxes.UpdateStatus(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func answerFrom(t *testing.T, h *webHarness, handler http.Handler) *signInServer {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	f := &signInServer{agent: api.HTTPSignInAgent(5*time.Second, 5*time.Second), addr: netip.MustParseAddrPort(srv.Listener.Addr().String())}
	h.service.SignInAgent = f
	return f
}

func reconnectOf(t *testing.T, body string) map[string]api.HarnessReconnect {
	t.Helper()
	var r api.Reconnected
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	out := map[string]api.HarnessReconnect{}
	for _, h := range r.Harnesses {
		out[h.Harness] = h
	}
	return out
}

func TestReconnectAsksEachHarnessOfTheOwnersRunningWorkspace(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"`+workspaceImage+`","remoteControl":["claude","codex","t3"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	home := t.TempDir()
	state := filepath.Join(home, ".local/state/hatch")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	ws := &login.Workspace{
		Home: home, HomeFS: os.DirFS(home), Env: fstest.MapFS{},
		States: func() map[string]string {
			return map[string]string{"claude": "connected", "codex": "waiting-login", "t3": "installing"}
		},
		Busy: func(harness string) bool { return harness == "claude" },
	}
	for _, n := range []string{"claude", "codex", "t3"} {
		hs, _ := login.HarnessNamed(n)
		ws.Harnesses = append(ws.Harnesses, hs)
	}
	f := answerFrom(t, h, ws.Handler(signInTokenOf(t, h, "rc")))
	asked := func() (files []string) {
		files, _ = filepath.Glob(filepath.Join(state, "*.reconnect"))
		return files
	}

	if status, body, _ := bob.do(http.MethodPost, "/api/workspaces/rc/reconnect", ""); status != http.StatusNotFound || len(f.called) != 0 {
		t.Fatalf("bob reconnecting ada's workspace: %d %s after %d calls to it, want 404 and none", status, body, len(f.called))
	}

	go func() {
		for t.Context().Err() == nil {
			for _, f := range asked() {
				_ = os.Remove(f)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", "")
	got := reconnectOf(t, body)
	if status != http.StatusOK || len(got) != 3 || got["claude"].Outcome != login.Busy || got["codex"].Outcome != login.NeedsSignIn || got["t3"].Outcome != login.Installing {
		t.Fatalf("reconnecting all: %d %s", status, body)
	}
	status, body, _ = ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", `{"harness":"claude","force":true}`)
	if got := reconnectOf(t, body); status != http.StatusOK || len(got) != 1 || got["claude"].Outcome != login.NeedsSignIn {
		t.Fatalf("forcing claude, whose login is gone: %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", `{"harness":"opencode"}`); status != http.StatusConflict || !strings.Contains(body, "turn it on in the edit form") {
		t.Errorf("a harness the workspace doesn't run: %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", `{"all":true}`); status != http.StatusBadRequest {
		t.Errorf("an unknown field: %d %s, want 400", status, body)
	}
}

func TestOneHarnesssFailureDoesntHideTheOthersReconnect(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"`+workspaceImage+`","remoteControl":["claude","codex","t3"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	setReady(t, h, "rc", metav1.ConditionTrue, "Ready")
	answerFrom(t, h, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/claude/reconnect":
			_, _ = w.Write([]byte(`{"outcome":"reconnecting"}`))
		case "/codex/reconnect":
			http.Error(w, "codex: "+login.ErrNotTaken.Error(), http.StatusConflict)
		default:
			_, _ = w.Write([]byte(`{"outcome":"waking"}`))
		}
	}))
	status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", "")
	got := reconnectOf(t, body)
	if status != http.StatusOK || got["claude"].Outcome != login.Reconnecting || got["claude"].Message != "" ||
		got["codex"].Outcome != "failed" || !strings.Contains(got["codex"].Message, "try again in a minute") {
		t.Fatalf("reconnecting all: %d %s", status, body)
	}
	if got["t3"].Outcome != "failed" || got["t3"].Message == "" {
		t.Errorf("an outcome a workspace can't report: %+v, want failed and why", got["t3"])
	}
}

func TestReconnectWakesASleepingWorkspaceWithinItsQuota(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"`+workspaceImage+`","remoteControl":["claude","codex"]}`)
	ada.do(http.MethodPost, "/api/workspaces/rc/sleep", "")
	mode := func() agentsv1beta1.SandboxOperatingMode {
		sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "rc", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return sb.Spec.OperatingMode
	}

	ada.do(http.MethodPost, "/api/workspaces", `{"name":"big","image":"`+workspaceImage+`","size":"large"}`)
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", ""); status != http.StatusBadRequest ||
		!strings.Contains(body, "workspace rc can't wake") || mode() != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Fatalf("past the quota: %d %s, mode %s; want 400 and still asleep", status, body, mode())
	}
	ada.do(http.MethodPost, "/api/workspaces/big/sleep", "")

	status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", "")
	got := reconnectOf(t, body)
	if status != http.StatusOK || got["claude"].Outcome != "waking" || got["codex"].Outcome != "waking" || mode() != agentsv1beta1.SandboxOperatingModeRunning {
		t.Fatalf("reconnecting a sleeping workspace: %d %s, mode %s", status, body, mode())
	}
	status, body, _ = ada.do(http.MethodPost, "/api/workspaces/rc/reconnect", `{"harness":"codex"}`)
	if got := reconnectOf(t, body); status != http.StatusOK || len(got) != 1 || got["codex"].Outcome != "starting" {
		t.Fatalf("reconnecting one that starts: %d %s", status, body)
	}
}

func TestReconnectSaysWhatToDoWhenItCant(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"plain","image":"`+workspaceImage+`"}`)
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","image":"`+workspaceImage+`","remoteControl":["codex","claude"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	reconnect := func(name string) (int, string) {
		t.Helper()
		status, body, _ := ada.do(http.MethodPost, "/api/workspaces/"+name+"/reconnect", "")
		return status, body
	}
	refused := func(what, name, want string) {
		t.Helper()
		if status, body := reconnect(name); status != http.StatusConflict || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s, want 409 saying %q", what, status, body, want)
		}
	}

	refused("a workspace without Remote Control", "plain", "turn it on in the edit form")
	bob := h.browser(t)
	bob.signIn("bob-sub")
	if status, body, _ := bob.do(http.MethodPost, "/api/workspaces/plain/reconnect", ""); status != http.StatusNotFound {
		t.Errorf("another User's workspace: %d %s, want 404 as for a missing one", status, body)
	}
	answerFrom(t, h, http.NotFoundHandler())
	refused("a workspace whose image has no reconnect", "rc", "put it to sleep and wake it once")

	closed := httptest.NewServer(http.NotFoundHandler())
	h.service.SignInAgent = &signInServer{agent: api.HTTPSignInAgent(time.Second, time.Second), addr: netip.MustParseAddrPort(closed.Listener.Addr().String())}
	closed.Close()
	if status, body := reconnect("rc"); status != http.StatusOK || reconnectOf(t, body)["codex"].Outcome != "starting" {
		t.Errorf("a starting workspace that doesn't listen yet: %d %s, want starting", status, body)
	}
	setReady(t, h, "rc", metav1.ConditionTrue, "Ready")
	if status, body := reconnect("rc"); status != http.StatusOK || reconnectOf(t, body)["codex"].Outcome != "failed" {
		t.Errorf("a running workspace that doesn't answer: %d %s, want failed", status, body)
	}

	sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
	legacy, _ := sandboxes.Get(context.Background(), "rc", metav1.GetOptions{})
	legacy.Spec.PodTemplate.Spec.Containers[0].Env = nil
	if _, err := sandboxes.Update(context.Background(), legacy, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	refused("a workspace from before web sign-in", "rc", "Save its Remote Control again")
	setReady(t, h, "rc", metav1.ConditionFalse, agentsv1beta1.SandboxReasonExpired)
	refused("an expired workspace", "rc", "its time limit ended")
}
