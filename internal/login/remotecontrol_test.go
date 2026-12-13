package login_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Harville-Labs/hatch/internal/login"
)

func TestAConnectedHarnessReportsTheLinkAndNameItsSupervisorFound(t *testing.T) {
	w, home, _ := workspaceWith(t, "claude", "codex")
	state := filepath.Join(home, ".local/state/hatch")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{
		"remote-control-claude.url": "https://claude.ai/code?environment=env_01\n",
		"remote-control-codex.name": "dev-box\n",
	} {
		if err := os.WriteFile(filepath.Join(state, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.States = func() map[string]string { return map[string]string{"claude": "connected", "codex": "starting"} }

	claude := harnessStatus(w, "claude")
	if claude.RemoteControlURL != "https://claude.ai/code?environment=env_01" {
		t.Errorf("claude link = %q", claude.RemoteControlURL)
	}
	if codex := harnessStatus(w, "codex"); codex.RemoteControlName != "" {
		t.Errorf("codex, still starting, reports the name %q left from an earlier session", codex.RemoteControlName)
	}
	w.States = func() map[string]string { return map[string]string{"codex": "connected"} }
	if codex := harnessStatus(w, "codex"); codex.RemoteControlName != "dev-box" {
		t.Errorf("codex name = %q", codex.RemoteControlName)
	}
	if _, err := login.ParseWorkspaceStatus(w.Status(context.Background())); err != nil {
		t.Errorf("the API refuses what the workspace reports: %v", err)
	}
}

func TestParseHarnessStatusDropsALinkNameOrStateItDoesntTrustAndKeepsTheRest(t *testing.T) {
	for _, st := range []login.HarnessStatus{
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "waiting-install"},
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "https://claude.ai.evil.example/code"},
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "https://claude.ai/codex-phish"},
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "http://claude.ai/code"},
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "https://claude.ai/code/x\u2502"},
		{Harness: "codex", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "https://claude.ai/code"},
		{Harness: "codex", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlName: "two words"},
		{Harness: "codex", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlName: "line\nbreak"},
	} {
		got, err := login.ParseHarnessStatus(st)
		if err != nil || got.RemoteControlURL != "" || got.RemoteControlName != "" || got.SignedIn != login.Yes ||
			(st.RemoteControl == "connected") != (got.RemoteControl == "connected") {
			t.Errorf("ParseHarnessStatus(%+v) = %+v, %v; want the odd field dropped and the rest kept", st, got, err)
		}
	}
	for _, st := range []login.HarnessStatus{
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "https://claude.ai/code"},
		{Harness: "claude", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlURL: "https://claude.ai/code/session_01ABC?x=1"},
		{Harness: "codex", SignedIn: login.Yes, RemoteControl: "connected", RemoteControlName: "dev.box-1"},
		{Harness: "t3", SignedIn: login.No, RemoteControl: "failed"},
	} {
		if got, err := login.ParseHarnessStatus(st); err != nil || got != st {
			t.Errorf("ParseHarnessStatus(%+v) = %+v, %v; want it unchanged", st, got, err)
		}
	}
}
