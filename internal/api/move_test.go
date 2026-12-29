package api_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func (h *harness) sandboxNamed(t *testing.T, name string) *agentsv1beta1.Sandbox {
	t.Helper()
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return sb
}

func TestMoveSessionMakesAWorkspaceThatStays(t *testing.T) {
	h := newHarness(t)
	got := mustCall(t, h.connect(t, "ada"), "move_session", map[string]any{"harness": "claude", "directory": "/Users/ada/it's", "size": "large"})
	name, _ := got["workspace"].(string)
	command, _ := got["command"].(string)
	sb := h.sandboxNamed(t, name)
	if !strings.HasPrefix(name, "move-") || sb.Spec.ShutdownTime != nil || sb.Annotations[workspace.RemoteControlAnnotation] != "claude" {
		t.Errorf("%s: shutdown %v, annotations %v; want a workspace that runs claude and is never deleted", name, sb.Spec.ShutdownTime, sb.Annotations)
	}
	pin := workspace.HostKeyLine(h.service.GatewayHostKey)
	if !strings.HasPrefix(command, "bash -s -- 'claude' '"+name+"' 'hatch.example.com' '22' '"+pin+`' '/Users/ada/it'\''s' 'https://claude.ai/code/' <<'`) {
		t.Errorf("command = %.300s", command)
	}
	for _, shell := range []string{"bash", "sh"} {
		check := exec.Command(shell, "-n")
		check.Stdin = strings.NewReader(command)
		if out, err := check.CombinedOutput(); err != nil {
			t.Errorf("%s can't read the command: %v %s", shell, err, out)
		}
	}
	if next, _ := got["next"].(string); !strings.Contains(next, "last step") || !strings.Contains(next, "stop working") {
		t.Errorf("next = %q", next)
	}
}

func TestMoveSessionFitsTheNewWorkspaceAndTheStepsToTheHarness(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	for harness, tc := range map[string]struct {
		remote  string
		command bool
		next    string
	}{
		"grok":    {"", true, "last step"},
		"scuttle": {"scuttle", true, "scuttle_thread_handoff"},
		"t3":      {"t3", false, "t3_thread_handoff"},
	} {
		got := mustCall(t, ada, "move_session", map[string]any{"harness": harness, "directory": "/src/app", "name": "to-" + harness, "size": "small"})
		if remote := h.sandboxNamed(t, "to-"+harness).Annotations[workspace.RemoteControlAnnotation]; remote != tc.remote {
			t.Errorf("%s: the new workspace runs Remote Control %q, want %q", harness, remote, tc.remote)
		}
		if _, command := got["command"]; command != tc.command {
			t.Errorf("%s: has a command: %t, want %t", harness, command, tc.command)
		}
		if next, _ := got["next"].(string); !strings.Contains(next, tc.next) {
			t.Errorf("%s: next = %q", harness, next)
		}
		mustCall(t, ada, "delete_workspace", map[string]any{"name": "to-" + harness, "confirm": "to-" + harness})
	}
}

func TestMoveSessionWakesTheWorkspaceItIsGiven(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "size": "small", "remoteControl": []string{"claude", "codex"}, "ttl": "8h"})
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "dev"})
	got := mustCall(t, ada, "move_session", map[string]any{"harness": "claude", "directory": "/src/app", "workspace": "dev"})
	if got["workspace"] != "dev" || h.sandboxNamed(t, "dev").Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning {
		t.Errorf("move_session = %v; want dev awake", got["workspace"])
	}
}

func TestMoveSessionRefusesWithTheNextStep(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "plain", "size": "small", "remoteControl": []string{"codex"}})
	for name, tc := range map[string]struct {
		as   string
		args map[string]any
		want string
	}{
		"from a workspace":    {"ada/plain", map[string]any{}, api.ErrMoveFromWorkspace.Error()},
		"unknown harness":     {"ada", map[string]any{"harness": "emacs"}, "harness must be one of: claude"},
		"relative directory":  {"ada", map[string]any{"directory": "src/app"}, api.ErrMoveDirectory.Error()},
		"two lines":           {"ada", map[string]any{"directory": "/src\nHATCH_MOVE\nid"}, api.ErrMoveDirectory.Error()},
		"no Remote Control":   {"ada", map[string]any{"workspace": "plain"}, "update_workspace with remoteControl [codex, claude]"},
		"size of an existing": {"ada", map[string]any{"workspace": "plain", "size": "large"}, api.ErrMoveShape.Error()},
		"others' workspace":   {"ada", map[string]any{"workspace": "theirs"}, "no workspace with that name"},
		"over quota":          {"ada", map[string]any{"size": "large"}, "over quota"},
		"over quota, next":    {"ada", map[string]any{"size": "large"}, "name one that list_workspaces shows"},
	} {
		args := map[string]any{"harness": "claude", "directory": "/src/app"}
		for k, v := range tc.args {
			args[k] = v
		}
		if _, errText := call(t, h.connect(t, tc.as), "move_session", args); !strings.Contains(errText, tc.want) {
			t.Errorf("%s: %q, want %q", name, errText, tc.want)
		}
	}
}
