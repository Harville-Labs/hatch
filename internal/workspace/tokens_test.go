package workspace_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestATokenMatchesOnlyItsUnexpiredOwner(t *testing.T) {
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	raw, err := workspace.NewToken("ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	if err != nil {
		t.Fatal(err)
	}
	tokens, made, err := workspace.AddToken(nil, "grok bot", workspace.HashToken(raw), now, workspace.TokenTTL)
	if err != nil || made.ExpiresAt != now.Add(30*24*time.Hour) {
		t.Fatalf("AddToken = %+v, %v", made, err)
	}
	holders := []workspace.TokenHolder{{Name: "ada", Tokens: tokens}, {Name: "bob"}}
	if name, _, err := workspace.TokenOwner(holders, workspace.HashToken(raw), now); err != nil || name != "ada" {
		t.Errorf("TokenOwner = %q, %v", name, err)
	}
	if _, _, err := workspace.TokenOwner(holders, workspace.HashToken(raw), made.ExpiresAt); !errors.Is(err, workspace.ErrTokenUnknown) {
		t.Errorf("an expired token: %v", err)
	}
	if _, _, err := workspace.TokenOwner(holders, workspace.HashToken(raw+"x"), now); !errors.Is(err, workspace.ErrTokenUnknown) {
		t.Errorf("another token: %v", err)
	}
	shared := []workspace.TokenHolder{{Name: "ada", Tokens: tokens}, {Name: "bob", Tokens: tokens}}
	if _, _, err := workspace.TokenOwner(shared, workspace.HashToken(raw), now); !errors.Is(err, workspace.ErrTokenUnknown) {
		t.Errorf("a hash two Users hold: %v", err)
	}
}

func TestAddTokenDropsExpiredOnesAndRefusesDuplicatesAndOverflow(t *testing.T) {
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	tokens, _, _ := workspace.AddToken(nil, "old", "h0", now.Add(-48*time.Hour), time.Hour)
	tokens, _, _ = workspace.AddToken(tokens, "bot", "h1", now, time.Hour)
	if len(tokens) != 1 || tokens[0].Name != "bot" {
		t.Fatalf("tokens = %+v, want the expired one dropped", tokens)
	}
	if _, _, err := workspace.AddToken(tokens, "bot", "h2", now, time.Hour); !errors.Is(err, workspace.ErrTokenExists) {
		t.Errorf("a duplicate name: %v", err)
	}
	for i := range workspace.MaxTokens - 1 {
		tokens, _, _ = workspace.AddToken(tokens, string(rune('a'+i)), "h", now, time.Hour)
	}
	if _, _, err := workspace.AddToken(tokens, "one-more", "h", now, time.Hour); !errors.Is(err, workspace.ErrTooManyTokens) {
		t.Errorf("past the limit: %v", err)
	}
	if _, err := workspace.RevokeToken(tokens, "nope"); !errors.Is(err, workspace.ErrNoToken) {
		t.Errorf("revoking a missing token: %v", err)
	}
	for raw, want := range map[string]bool{"": true, "1h": true, "8760h": true, "8761h": false, "59m": false, "x": false} {
		if _, err := workspace.ParseTokenTTL(raw); (err == nil) != want {
			t.Errorf("ParseTokenTTL(%q) = %v", raw, err)
		}
	}
}
