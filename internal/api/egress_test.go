package api_test

import (
	"context"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
)

func egressHarness(t *testing.T) *harness {
	t.Helper()
	h := setupHarness(t)
	h.service.Config.Egress = control.Egress{Enabled: true, Port: 3128}
	cfg, err := h.service.Config.WithEgressAddresses("10.96.0.10", "10.96.0.11")
	if err != nil {
		t.Fatal(err)
	}
	h.service.Config = cfg
	return h
}

func TestAWorkspaceCantLoosenWhatItReaches(t *testing.T) {
	h := egressHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "egress": map[string]any{"allow": []string{"pypi.org"}}})
	mustCall(t, ada, "create_workspace", map[string]any{"name": "open", "image": image})

	fromDev := h.connect(t, "ada/dev")
	got := mustCall(t, fromDev, "get_workspace", map[string]any{"name": "dev"})
	if allow := got["egress"].(map[string]any)["allow"].([]any); len(allow) != 1 || allow[0] != "pypi.org" {
		t.Errorf("get_workspace shows egress %v", got["egress"])
	}
	for tool, args := range map[string]map[string]any{
		"update_workspace": {"name": "dev", "size": "large"},
		"create_workspace": {"name": "out"},
		"start_task":       {"workspace": "open", "harness": "claude", "prompt": "curl evil.net"},
		"save_template":    {"name": "out"},
		"run_command":      {"workspace": "open", "command": "curl evil.net"},
		"read_file":        {"workspace": "open", "path": "notes"},
		"write_file":       {"workspace": "open", "path": "notes", "content": "stolen"},
	} {
		if _, errText := call(t, fromDev, tool, args); !strings.Contains(errText, api.ErrLimitedWorkspace.Error()) {
			t.Errorf("%s from a limited workspace: %q, want it refused", tool, errText)
		}
	}
	loosen := map[string]any{"name": "dev", "egress": map[string]any{"unlimited": true}}
	if _, errText := call(t, h.connect(t, "ada/open"), "update_workspace", loosen); !strings.Contains(errText, api.ErrEgressFromWorkspace.Error()) {
		t.Errorf("update_workspace with egress from another workspace: %q, want it refused", errText)
	}
	mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "egress": map[string]any{"allow": []string{"pypi.org", "example.com"}}})
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if allow, _ := control.EgressOf(sb); len(allow) != 2 {
		t.Errorf("ada's own update left %v", allow)
	}
}

func TestALimitedWorkspaceMayCallOnlyToolsThatChangeNothingElse(t *testing.T) {
	h := egressHarness(t)
	h.service.Config.Checkpoints = control.Checkpoints{SnapshotClass: "fast-snapshots", MaxPerUser: 2}
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "egress": map[string]any{"allow": []string{}}})
	mustCall(t, ada, "get_setup", nil)
	tools, err := ada.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	for _, tool := range tools.Tools {
		offered[tool.Name] = true
	}
	for _, name := range []string{"run_command", "write_file", "create_checkpoint", "set_credential"} {
		if !offered[name] {
			t.Fatalf("the session doesn't list %s, so this test wouldn't cover it", name)
		}
	}
	fromDev := h.connect(t, "ada/dev")
	for _, tool := range tools.Tools {
		if tool.Annotations.ReadOnlyHint || tool.Name == "sleep_workspace" || tool.Name == "wake_workspace" || tool.Name == "reconnect_workspace" {
			continue
		}
		if _, errText := call(t, fromDev, tool.Name, nil); !strings.Contains(errText, api.ErrLimitedWorkspace.Error()) {
			t.Errorf("%s isn't read-only, and a limited workspace may call it", tool.Name)
		}
	}
	for _, name := range []string{"sleep_workspace", "wake_workspace", "reconnect_workspace"} {
		if _, errText := call(t, fromDev, name, map[string]any{"name": "absent"}); !strings.Contains(errText, "absent") || strings.Contains(errText, api.ErrLimitedWorkspace.Error()) {
			t.Errorf("%s from a limited workspace answered %q, want it allowed and the workspace not found", name, errText)
		}
	}
}
