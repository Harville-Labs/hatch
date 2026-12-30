package api_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/control"
)

func stubSync(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	if err := os.WriteFile(filepath.Join(dir, "sync"), []byte("#!/bin/sh\necho \"$@\" >>'"+log+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func TestACheckpointStartsNewWorkspacesForItsOwnerOnly(t *testing.T) {
	h := newWebHarness(t, webSecret)
	h.service.Config.Checkpoints = control.Checkpoints{SnapshotClass: "fast-snapshots", MaxPerUser: 2}
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest","disk":"12Gi"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	serveCommands(t, h)
	flushes := stubSync(t)
	adas, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	bobs, err := connectWithToken(t, h, makeToken(t, bob, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}

	got := mustCall(t, adas, "create_checkpoint", map[string]any{"workspace": "dev", "name": "ready"})
	if got["name"] != "ready" || got["workspace"] != "dev" || got["disk"] != "12Gi" || got["warning"] != nil {
		t.Fatalf("create_checkpoint = %v", got)
	}
	if args, err := os.ReadFile(flushes); err != nil || string(args) != "-f .\n" {
		t.Errorf("sync ran with %q, %v; want only the home volume flushed", args, err)
	}
	if ran := mustCall(t, adas, "list_commands", map[string]any{"workspace": "dev"})["commands"].([]any); len(ran) != 0 {
		t.Errorf("list_commands shows hatch's own flush: %v", ran)
	}
	if _, msg := call(t, adas, "create_checkpoint", map[string]any{"workspace": "dev", "name": "ready"}); !strings.Contains(msg, "already have a checkpoint") {
		t.Errorf("a second checkpoint of the same name: %q", msg)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(flushes), "sync"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := mustCall(t, adas, "create_checkpoint", map[string]any{"workspace": "dev"}); got["warning"] == nil {
		t.Errorf("a checkpoint whose flush failed carries no warning: %v", got)
	}
	if _, msg := call(t, adas, "create_checkpoint", map[string]any{"workspace": "dev"}); !strings.Contains(msg, "at most 2") {
		t.Errorf("a checkpoint past the limit: %q", msg)
	}

	if _, msg := call(t, adas, "create_workspace", map[string]any{"name": "tiny", "fromCheckpoint": "ready", "disk": "5Gi"}); !strings.Contains(msg, "smaller than the checkpoint's") {
		t.Errorf("a disk smaller than the checkpoint: %q", msg)
	}
	if _, msg := call(t, adas, "create_workspace", map[string]any{"name": "repo", "fromCheckpoint": "ready", "setup": "true"}); !strings.Contains(msg, "takes no repo") {
		t.Errorf("a checkpoint with a setup command: %q", msg)
	}
	if fork := mustCall(t, adas, "create_workspace", map[string]any{"name": "fork", "fromCheckpoint": "ready"}); fork["name"] != "fork" {
		t.Fatalf("create_workspace = %v", fork)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "fork", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	copied := 0
	for _, v := range sb.Spec.VolumeClaimTemplates {
		if v.Spec.DataSource == nil {
			continue
		}
		copied++
		if v.Name != control.HomeVolume || v.Spec.DataSource.Kind != "VolumeSnapshot" || v.Spec.DataSource.Name != "hatch-cp-ada.ready" || v.Spec.Resources.Requests.Storage().String() != "12Gi" {
			t.Errorf("volume %s copies %+v at %s", v.Name, v.Spec.DataSource, v.Spec.Resources.Requests.Storage())
		}
	}
	if copied != 1 {
		t.Errorf("%d volumes start from the checkpoint, want the home volume", copied)
	}

	if _, msg := call(t, bobs, "create_checkpoint", map[string]any{"workspace": "dev"}); !strings.Contains(msg, "no workspace with that name") {
		t.Errorf("bob saved ada's workspace: %q", msg)
	}
	if _, msg := call(t, bobs, "create_workspace", map[string]any{"name": "stolen", "fromCheckpoint": "ready"}); !strings.Contains(msg, "no checkpoint of that name") {
		t.Errorf("bob started from ada's checkpoint: %q", msg)
	}
	if _, msg := call(t, bobs, "delete_checkpoint", map[string]any{"name": "ready"}); !strings.Contains(msg, "no checkpoint of that name") {
		t.Errorf("bob deleted ada's checkpoint: %q", msg)
	}
	if list, _ := mustCall(t, bobs, "list_checkpoints", nil)["checkpoints"].([]any); len(list) != 0 {
		t.Errorf("bob sees %v", list)
	}
	if left, _ := mustCall(t, adas, "delete_checkpoint", map[string]any{"name": "ready"})["checkpoints"].([]any); len(left) != 1 {
		t.Errorf("after a delete ada has %v, want the other checkpoint", left)
	}
}

func TestACheckpointSaysWhenTheRunningDiskWasNotFlushed(t *testing.T) {
	h := newWebHarness(t, webSecret)
	h.service.Config.Checkpoints = control.Checkpoints{SnapshotClass: "fast-snapshots", MaxPerUser: 2}
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	got, err := h.service.CreateCheckpoint(context.Background(), "ada", control.CheckpointInput{Workspace: "dev"})
	if err != nil || !strings.Contains(got.Warning, "couldn't flush") {
		t.Errorf("a checkpoint of a workspace hatch can't reach = %+v, %v; want a warning", got, err)
	}
}

func TestCheckpointsAreOffWithoutASnapshotClass(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, msg := call(t, cs, "create_workspace", map[string]any{"name": "fork", "fromCheckpoint": "ready"}); !strings.Contains(msg, "has no checkpoints") {
		t.Errorf("fromCheckpoint with checkpoints off: %q", msg)
	}
}
