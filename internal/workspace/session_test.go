package workspace_test

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestGrantsAllowASessionOnlyWhileItsKeySpeaksForWhomItDid(t *testing.T) {
	ada, bob, dev := hatchtest.PublicKey(t), hatchtest.PublicKey(t), hatchtest.PublicKey(t)
	g := workspace.Grants{
		Users: []workspace.Owner{
			{Name: "ada", Exists: true, Keys: []ssh.PublicKey{ada}},
			{Name: "bob", Exists: true, Keys: []ssh.PublicKey{bob}},
		},
		Workspaces: map[workspace.Name]workspace.Name{"web": "ada", "db": "bob"},
		MCPKeys:    []workspace.WorkspaceKey{{Workspace: "web", Owner: "ada", Line: workspace.HostKeyLine(dev)}},
	}
	cases := []struct {
		name    string
		session workspace.Session
		want    bool
	}{
		{"the owner's key in their workspace", workspace.Session{Login: "web", Key: ada, As: "ada"}, true},
		{"a key its User no longer has", workspace.Session{Login: "web", Key: hatchtest.PublicKey(t), As: "ada"}, false},
		{"a workspace that changed owner", workspace.Session{Login: "db", Key: ada, As: "ada"}, false},
		{"a workspace that is gone", workspace.Session{Login: "old", Key: ada, As: "ada"}, false},
		{"the API as the key's User", workspace.Session{Login: workspace.Reserved, Key: bob, As: "bob"}, true},
		{"the API as a User the key no longer speaks for", workspace.Session{Login: workspace.Reserved, Key: bob, As: "ada"}, false},
		{"the API as a workspace's MCP key", workspace.Session{Login: workspace.Reserved, Key: dev, As: "ada/web"}, true},
		{"the API as a key no one has", workspace.Session{Login: workspace.Reserved, Key: hatchtest.PublicKey(t), As: "ada"}, false},
	}
	for _, c := range cases {
		if got := g.Allows(c.session); got != c.want {
			t.Errorf("%s: Allows = %t, want %t", c.name, got, c.want)
		}
	}
	gone := workspace.Grants{Users: []workspace.Owner{{Name: "ada"}}, Workspaces: g.Workspaces}
	if gone.Allows(workspace.Session{Login: "web", Key: ada, As: "ada"}) {
		t.Error("a User that no longer exists still keeps their session")
	}
}

func TestASessionsKeyBelongsToTheUserItSpokeFor(t *testing.T) {
	cases := []struct {
		session workspace.Session
		want    workspace.Name
		ok      bool
	}{
		{workspace.Session{Login: "web", As: "ada"}, "ada", true},
		{workspace.Session{Login: workspace.Reserved, As: "ada"}, "ada", true},
		{workspace.Session{Login: workspace.Reserved, As: "ada/web"}, "", false},
	}
	for _, c := range cases {
		if got, ok := c.session.KeyOwner(); got != c.want || ok != c.ok {
			t.Errorf("KeyOwner(%s as %s) = %q, %t; want %q, %t", c.session.Login, c.session.As, got, ok, c.want, c.ok)
		}
	}
}

func TestUseIsRecordedAtMostOncePerInterval(t *testing.T) {
	at := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		last time.Time
		want bool
	}{
		{"never recorded", time.Time{}, true},
		{"recorded a minute ago", at.Add(-time.Minute), false},
		{"recorded just under an hour ago", at.Add(-workspace.UseInterval + time.Second), false},
		{"recorded an hour ago", at.Add(-workspace.UseInterval), true},
	}
	for _, c := range cases {
		if got := workspace.UseDue(c.last, at); got != c.want {
			t.Errorf("%s: UseDue = %t, want %t", c.name, got, c.want)
		}
	}
}

func TestUsePatchRecordsTheKeyAndForgetsRemovedOnes(t *testing.T) {
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hatchtest.PublicKey(t))))
	fp := workspace.DescribeKeys([]string{line})[0].Fingerprint
	at := time.Date(2026, 12, 13, 12, 0, 0, 500, time.UTC)

	patch := workspace.UsePatch([]string{line}, map[string]time.Time{"SHA256:gone": at.Add(-48 * time.Hour)}, fp, at)
	if got := patch[fp]; got == nil || !got.Equal(at.Truncate(time.Second)) {
		t.Fatalf("patch[%s] = %v, want %s", fp, got, at.Truncate(time.Second))
	}
	if got, ok := patch["SHA256:gone"]; !ok || got != nil {
		t.Fatalf("patch = %v, want SHA256:gone set to null", patch)
	}
	if patch := workspace.UsePatch([]string{line}, map[string]time.Time{fp: at.Add(-time.Minute)}, fp, at); patch != nil {
		t.Fatalf("patch = %v for a key recorded a minute ago, want none", patch)
	}
}
