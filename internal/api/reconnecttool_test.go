package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/login"
)

type reconnects struct {
	mu   sync.Mutex
	seen []string
}

func (r *reconnects) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := strings.Join(r.seen, " ")
	r.seen = nil
	return seen
}

func workingClaude(t *testing.T) (*harness, *reconnects) {
	t.Helper()
	h := setupHarness(t)
	mustCall(t, h.connect(t, "ada"), "create_workspace", map[string]any{"name": "rc", "image": workspaceImage, "remoteControl": []string{"claude", "codex"}})
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	r := &reconnects{}
	web := &webHarness{sandbox: h.sandbox, service: h.service}
	setReady(t, web, "rc", metav1.ConditionTrue, "Ready")
	answerFrom(t, web, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		harness := strings.Split(req.URL.Path, "/")[1]
		var in login.ReconnectInput
		_ = json.NewDecoder(req.Body).Decode(&in)
		outcome := login.Reconnecting
		if harness == "claude" && !in.Force {
			outcome = login.Busy
		}
		r.mu.Lock()
		if outcome == login.Reconnecting {
			r.seen = append(r.seen, harness)
		}
		r.mu.Unlock()
		_ = json.NewEncoder(w).Encode(login.Reconnected{Outcome: outcome})
	}))
	return h, r
}

func outcomes(out map[string]any) map[string]string {
	got := map[string]string{}
	for _, v := range out["harnesses"].([]any) {
		h := v.(map[string]any)
		got[h["harness"].(string)] = h["outcome"].(string)
	}
	return got
}

func TestReconnectWorkspaceSkipsAnAgentThatWorksUnlessForced(t *testing.T) {
	h, r := workingClaude(t)
	ada := h.connect(t, "ada")
	got := outcomes(mustCall(t, ada, "reconnect_workspace", map[string]any{"name": "rc"}))
	if got["claude"] != "busy" || got["codex"] != "reconnecting" || r.take() != "codex" {
		t.Fatalf("reconnect_workspace = %v, want claude busy and codex reconnecting", got)
	}
	got = outcomes(mustCall(t, ada, "reconnect_workspace", map[string]any{"name": "rc", "harness": "claude", "force": true}))
	if len(got) != 1 || got["claude"] != "reconnecting" || r.take() != "claude" {
		t.Fatalf("a forced reconnect_workspace = %v, want claude alone reconnecting", got)
	}
	if _, errText := call(t, h.connect(t, "bob"), "reconnect_workspace", map[string]any{"name": "rc", "force": true}); !strings.Contains(errText, "no workspace with that name") || r.take() != "" {
		t.Errorf("bob reconnecting ada's workspace: %q, want it reported as missing", errText)
	}
	if _, errText := call(t, ada, "reconnect_workspace", map[string]any{"name": "rc", "harness": "t3"}); !strings.Contains(errText, "doesn't run Remote Control for that harness") {
		t.Errorf("a harness the workspace doesn't run: %q", errText)
	}
}

func TestReconnectWorkspaceWakesASleepingWorkspace(t *testing.T) {
	h, r := workingClaude(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "rc"})
	got := outcomes(mustCall(t, ada, "reconnect_workspace", map[string]any{"name": "rc"}))
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "rc", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got["claude"] != "waking" || got["codex"] != "waking" || sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning || r.take() != "" {
		t.Errorf("reconnect_workspace = %v, mode %s; want it to wake", got, sb.Spec.OperatingMode)
	}
}

func TestAnAgentInAWorkspaceDoesntRestartItselfByAccident(t *testing.T) {
	h, r := workingClaude(t)
	inside := h.connect(t, "ada/rc")
	for _, args := range []map[string]any{
		{"name": "rc"}, {"name": "rc", "harness": "codex"}, {"name": "rc", "force": true},
	} {
		if _, errText := call(t, inside, "reconnect_workspace", args); !strings.Contains(errText, api.ErrReconnectSelf.Error()) || r.take() != "" {
			t.Errorf("reconnect_workspace(%v) from inside rc: %q, want it refused and nothing restarted", args, errText)
		}
	}
	mustCall(t, inside, "reconnect_workspace", map[string]any{"name": "rc", "harness": "codex", "force": true})
	if got := r.take(); got != "codex" {
		t.Errorf("a forced reconnect of codex restarted %q", got)
	}
	mustCall(t, h.connect(t, "ada"), "create_workspace", map[string]any{"name": "other", "image": workspaceImage})
	mustCall(t, h.connect(t, "ada/other"), "reconnect_workspace", map[string]any{"name": "rc", "harness": "codex"})
	if got := r.take(); got != "codex" {
		t.Errorf("a reconnect from another workspace restarted %q", got)
	}
}
