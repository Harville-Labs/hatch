package api_test

import (
	"strings"
	"testing"
)

func TestAGPUWorkspaceCountsAgainstTheGPUQuota(t *testing.T) {
	h := newHarness(t)
	if _, errText := call(t, h.connect(t, "ada"), "create_workspace", map[string]any{"name": "train", "image": image, "size": "gpu"}); !strings.Contains(errText, "gpu would total 1, above the quota of 0") {
		t.Fatalf("a GPU workspace for a User without a gpu quota: %q", errText)
	}

	bob := h.connect(t, "bob")
	created := mustCall(t, bob, "create_workspace", map[string]any{"name": "train", "image": image, "size": "gpu", "disk": "1Gi"})
	if created["gpu"] != 1.0 || created["size"] != "gpu" {
		t.Errorf("create_workspace reported gpu %v and size %v, want 1 and gpu", created["gpu"], created["size"])
	}
	got := mustCall(t, bob, "get_quota", nil)
	if quota, used := got["quota"].(map[string]any), got["used"].(map[string]any); quota["gpu"] != 1.0 || used["gpu"] != 1.0 {
		t.Errorf("get_quota = %v, want a gpu quota of 1 with 1 used", got)
	}
	if _, errText := call(t, bob, "create_workspace", map[string]any{"name": "more", "image": image, "size": "gpu", "disk": "1Gi"}); !strings.Contains(errText, "gpu would total 2, above the quota of 1") {
		t.Errorf("a second GPU workspace: %q", errText)
	}
	mustCall(t, bob, "sleep_workspace", map[string]any{"name": "train"})
	resized := mustCall(t, bob, "update_workspace", map[string]any{"name": "train", "size": "small"})
	if _, ok := resized["gpu"]; ok {
		t.Errorf("a workspace resized to small still reports gpu %v", resized["gpu"])
	}
	mustCall(t, bob, "create_workspace", map[string]any{"name": "more", "image": image, "size": "gpu", "disk": "1Gi"})
}

func TestDockerIsRefusedOnAGPUSizeThatRunsOnTheNodesKernel(t *testing.T) {
	h := newHarness(t)
	_, errText := call(t, h.connect(t, "bob"), "create_workspace", map[string]any{"name": "train", "image": image, "size": "gpu", "docker": true})
	if !strings.Contains(errText, "RuntimeClass nvidia runs on the node's kernel") {
		t.Fatalf("Docker on a runc GPU size: %q", errText)
	}
}
