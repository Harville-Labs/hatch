package workspace_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	appKey   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f app"
	otherKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB8eHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgEA laptop"
)

func TestParseScopesKeepsOnlyKnownScopes(t *testing.T) {
	got, err := workspace.ParseScopes("ssh read read")
	if err != nil || !slices.Equal(got, []workspace.Scope{workspace.ScopeRead, workspace.ScopeSSH}) {
		t.Errorf("ParseScopes = %v, %v", got, err)
	}
	for _, raw := range []string{"", " ", "read admin"} {
		if _, err := workspace.ParseScopes(raw); !errors.Is(err, workspace.ErrScope) {
			t.Errorf("ParseScopes(%q) = %v", raw, err)
		}
	}
}

func TestAnAppConnectedTwiceGetsTwoTokens(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	tokens, first, err := workspace.AddApp(nil, "Scuttle", "a", []workspace.Scope{workspace.ScopeRead}, now)
	if err != nil {
		t.Fatal(err)
	}
	tokens, second, err := workspace.AddApp(tokens, "Scuttle", "b", []workspace.Scope{workspace.ScopeSSH}, now)
	if err != nil || first.Name != "Scuttle" || second.Name != "Scuttle 2" || len(tokens) != 2 {
		t.Fatalf("tokens = %+v, %v", tokens, err)
	}
	if !slices.Equal(tokens[1].Scopes, []workspace.Scope{workspace.ScopeSSH}) {
		t.Errorf("the second token's scopes = %v", tokens[1].Scopes)
	}
}

func TestAnAppsKeysEndWithItAndNeverReplaceOthers(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	keys, _, err := workspace.Keys{}.Connect("laptop", otherKey, "claude-code 2", now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	app := workspace.APIToken{Name: "Scuttle", ExpiresAt: now.Add(48 * time.Hour)}
	if _, _, err := keys.ConnectApp(app, "laptop", appKey, now); !errors.Is(err, workspace.ErrComputerHeld) {
		t.Errorf("taking over a computer's name: %v", err)
	}
	if _, _, err := keys.ConnectApp(app, "mine", otherKey, now); !errors.Is(err, workspace.ErrComputerHeld) {
		t.Errorf("taking over a computer's key: %v", err)
	}
	keys, c, err := keys.ConnectApp(app, "scuttle-laptop", appKey, now)
	if err != nil || !c.ExpiresAt.Equal(app.ExpiresAt) {
		t.Fatalf("ConnectApp = %+v, %v", c, err)
	}
	keys = keys.DisconnectApp(app, now)
	if len(keys.Lines) != 1 || len(keys.Computers) != 1 || keys.Computers[0].Name != "laptop" {
		t.Errorf("after DisconnectApp: %+v", keys)
	}
}

func TestDisconnectingAnAppExpiresAUsersOnlyKey(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	app := workspace.APIToken{Name: "Scuttle", ExpiresAt: now.Add(48 * time.Hour)}
	keys, _, err := workspace.Keys{}.ConnectApp(app, "laptop", appKey, now)
	if err != nil {
		t.Fatal(err)
	}
	keys = keys.DisconnectApp(app, now)
	if len(keys.Lines) != 1 || len(keys.Active(now)) != 0 {
		t.Errorf("the User has %d lines, %d of them active", len(keys.Lines), len(keys.Active(now)))
	}
}

func TestAnAppConnectedAgainAfterItExpiredKeepsItsNameAndComputer(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	tokens, first, err := workspace.AddApp(nil, "Scuttle", "a", []workspace.Scope{workspace.ScopeSSH}, now)
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := workspace.Keys{}.ConnectApp(first, "laptop", appKey, now)
	if err != nil {
		t.Fatal(err)
	}
	later := first.ExpiresAt.Add(time.Hour)
	_, again, err := workspace.AddApp(tokens, "Scuttle", "b", []workspace.Scope{workspace.ScopeSSH}, later)
	if err != nil || again.Name != "Scuttle" {
		t.Fatalf("connected again as %q, %v", again.Name, err)
	}
	other := workspace.APIToken{Name: "Other", ExpiresAt: later.Add(48 * time.Hour)}
	for _, app := range []workspace.APIToken{again, other} {
		if _, _, err := keys.ConnectApp(app, "laptop", appKey, later); err != nil {
			t.Errorf("%s reusing an expired computer: %v", app.Name, err)
		}
	}
}
