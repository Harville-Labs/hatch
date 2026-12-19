package api_test

import (
	"context"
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
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/login"
)

// serveRemoteControl runs a workspace's sign-in server whose codex
// supervisor reports state, and has found the machine name box. Like the
// real supervisor, it reports installing once asked to retry an install.
func serveRemoteControl(t *testing.T, h *webHarness, name, state string) {
	t.Helper()
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".local/state/hatch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "remote-control-codex.name"), []byte("box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	codex, _ := login.HarnessNamed("codex")
	ws := &login.Workspace{
		Home: home, HomeFS: os.DirFS(home), Env: fstest.MapFS{}, Harnesses: []login.Harness{codex},
		States: func() map[string]string {
			if _, err := os.Stat(filepath.Join(dir, "remote-control-codex.retry")); err == nil {
				return map[string]string{"codex": "installing"}
			}
			return map[string]string{"codex": state}
		},
		Wait: time.Second, Grace: 100 * time.Millisecond,
	}
	srv := httptest.NewServer(ws.Handler(control.SignInToken(sb)))
	t.Cleanup(srv.Close)
	h.service.SignInAgent = &signInServer{agent: api.HTTPSignInAgent(5*time.Second, 5*time.Second), addr: netip.MustParseAddrPort(srv.Listener.Addr().String())}
	sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionReady), Status: metav1.ConditionTrue, Reason: "Ready", LastTransitionTime: metav1.Now()}}
	if _, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).UpdateStatus(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestWaitAnswersOnceRemoteControlIsConnectedWithTheNameToPick(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	serveRemoteControl(t, h, "rc", "connected")

	got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "rc", Timeout: "5s"})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ready || len(got.RemoteControl) != 1 || got.RemoteControl[0].RemoteControlName != "box" || got.RemoteControl[0].App != "https://chatgpt.com/codex" {
		t.Fatalf("wait = %+v", got)
	}
	if got.Workspace.SSH == "" || !strings.Contains(got.Workspace.SSHConfig, "Host rc\n") {
		t.Errorf("wait doesn't carry the ssh command and config: %+v", got.Workspace)
	}
}

func TestWaitStopsAtASignInOnlyItsOwnerCanDo(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	serveRemoteControl(t, h, "rc", "waiting-login")
	h.service.AppURL = h.url

	start := time.Now()
	got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "rc", Timeout: "1m"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Ready || !strings.Contains(got.Next, "codex isn't signed in in this workspace: the owner signs in from the workspace's page ("+h.url+"/workspaces/rc)") || time.Since(start) > 10*time.Second {
		t.Fatalf("wait = %+v after %s; want it to answer at once with the sign-in to do", got, time.Since(start))
	}
}

func TestWaitKeepsWaitingWhileACLIInstalls(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	serveRemoteControl(t, h, "rc", "installing")

	got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "rc", Timeout: "4s"})
	if err != nil || got.Ready || !strings.HasPrefix(got.Next, "still not ready after 4s") || got.RemoteControl[0].RemoteControl != "installing" {
		t.Fatalf("wait = %+v, %v; want it to wait out the install", got, err)
	}
}

func TestAFailedInstallStopsWaitAndRetryInstallStartsItAgain(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	serveRemoteControl(t, h, "rc", "install-failed")

	got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "rc", Timeout: "1m"})
	if err != nil || got.Ready || !strings.Contains(got.Next, "codex couldn't be installed") || !strings.Contains(got.Next, "Retry install") {
		t.Fatalf("wait = %+v, %v; want it to answer at once with how to retry", got, err)
	}
	bob := h.browser(t)
	bob.signIn("bob-sub")
	if status, body, _ := bob.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex/install", ""); status != http.StatusNotFound {
		t.Fatalf("bob retrying ada's install answered %d %s; want 404", status, body)
	}
	status, body, _ := ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex/install", "")
	if status != http.StatusOK || !strings.Contains(body, `"remoteControl":"installing"`) {
		t.Fatalf("Retry install answered %d %s", status, body)
	}
	if status, body, _ = ada.do(http.MethodPost, "/api/workspaces/rc/sign-ins/codex/install", ""); status != http.StatusConflict {
		t.Fatalf("a second Retry install while it installs answered %d %s; want 409", status, body)
	}
}

func TestWaitTimesOutWhileTheWorkspaceStarts(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"slow"}`)
	got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "slow", Timeout: "1s"})
	if err != nil || got.Ready || !strings.HasPrefix(got.Next, "still not ready after 1s") {
		t.Fatalf("wait = %+v, %v", got, err)
	}
	for _, timeout := range []string{"16m", "-1s", "soon"} {
		if _, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "slow", Timeout: timeout}); err != api.ErrWaitTimeout {
			t.Errorf("timeout %q: %v", timeout, err)
		}
	}
}

func TestWaitFollowsTheRepoAndSetupCommand(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"app","repo":"https://github.com/org/app.git","setup":"make"}`)
	setStatus := func(status string) {
		sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "app", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		sb.Annotations = map[string]string{idle.SetupStatusAnnotation: status}
		if sb, err = h.sandbox.AgentsV1beta1().Sandboxes(namespace).Update(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
		sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionReady), Status: metav1.ConditionTrue, Reason: "Ready", LastTransitionTime: metav1.Now()}}
		if _, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).UpdateStatus(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		status, next string
		ready        bool
	}{
		{"cloning", "it is cloning https://github.com/org/app.git", false},
		{"setting-up", "running its setup command", false},
		{"clone-failed", "Account page", false},
		{"setup-failed", "hatch-setup over SSH", false},
		{"ready", "connect over SSH", true},
	} {
		setStatus(tt.status)
		got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "app", Timeout: "1s"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Ready != tt.ready || !strings.Contains(got.Next, tt.next) || got.Workspace.SetupStatus != tt.status {
			t.Errorf("wait while %s = ready %v, next %q, status %q; want ready %v and next with %q", tt.status, got.Ready, got.Next, got.Workspace.SetupStatus, tt.ready, tt.next)
		}
	}
}
