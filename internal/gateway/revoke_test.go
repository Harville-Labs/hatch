package gateway_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

type fakeAdmin struct {
	mu     sync.Mutex
	killed []string
}

func (a *fakeAdmin) KillSession(_ context.Context, id string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.killed = append(a.killed, id)
	return true, nil
}

// sessionGateway is a gateway in front of workspace dev, owned by ada, whose
// keys are k.user and other.
func sessionGateway(t *testing.T, k keys) (*gateway.Gateway, *fakeSandboxes, *fakeAdmin, ssh.PublicKey) {
	t.Helper()
	other := newPublicKey(t)
	s := &fakeSandboxes{
		current: k.observation(workspace.Running, true, "10.0.0.7"),
		users:   []workspace.Owner{{Name: "ada", Exists: true, Keys: []ssh.PublicKey{k.user, other}}},
		owners:  map[workspace.Name]workspace.Name{"dev": "ada"},
	}
	s.current.Owner.Keys = s.users[0].Keys
	admin := &fakeAdmin{}
	g := k.gateway(s, time.Second)
	g.Admin = admin
	g.API = gateway.API{Addr: "hatch-api.hatch.svc:22", HostKey: newPublicKey(t)}
	return g, s, admin, other
}

func open(t *testing.T, g *gateway.Gateway, user, id string, keys ...ssh.PublicKey) {
	t.Helper()
	c := conn(user, id)
	for _, key := range keys {
		_, _ = g.Connect(context.Background(), c, key.Marshal())
	}
	g.PluginConfig().PipeStartCallback(c)
}

func (f *fakeSandboxes) revoke(user workspace.Name, key ssh.PublicKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, u := range f.users {
		if u.Name == user {
			f.users[i].Keys = slices.DeleteFunc(slices.Clone(u.Keys), func(k ssh.PublicKey) bool { return string(k.Marshal()) == string(key.Marshal()) })
		}
	}
}

func (f *fakeSandboxes) recorded(t *testing.T, want int) []string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		got := slices.Clone(f.used)
		f.mu.Unlock()
		if len(got) >= want || time.Now().After(deadline) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEndRevokedClosesOnlyTheSessionsOfTheRevokedKey(t *testing.T) {
	k := newKeys(t)
	g, s, admin, other := sessionGateway(t, k)
	stranger := newPublicKey(t)

	open(t, g, "dev", "laptop", stranger, other, k.user)
	open(t, g, "dev", "desktop", other)
	open(t, g, "hatch", "mcp", k.user)
	open(t, g, "hatch", "mcp-desktop", other)
	ctx := context.Background()
	if err := g.EndRevoked(ctx); err != nil || len(admin.killed) != 0 {
		t.Fatalf("EndRevoked with no key revoked = %v, killed %v; want nothing killed", err, admin.killed)
	}

	s.revoke("ada", k.user)
	if err := g.EndRevoked(ctx); err != nil {
		t.Fatal(err)
	}
	slices.Sort(admin.killed)
	if want := []string{"laptop", "mcp"}; !slices.Equal(admin.killed, want) {
		t.Fatalf("killed %v, want %v: the sessions that signed in with the revoked key, matched by the last key accepted on each connection", admin.killed, want)
	}
	if err := g.EndRevoked(ctx); err != nil || len(admin.killed) != 2 {
		t.Fatalf("a second round killed %v, %v; an ended session is forgotten", admin.killed, err)
	}
}

func TestASessionWhosePipeEndedIsNeverKilled(t *testing.T) {
	k := newKeys(t)
	g, s, admin, _ := sessionGateway(t, k)

	open(t, g, "dev", "laptop", k.user)
	g.PluginConfig().PipeErrorCallback(conn("dev", "laptop"), nil)
	s.revoke("ada", k.user)
	if err := g.EndRevoked(context.Background()); err != nil || len(admin.killed) != 0 {
		t.Fatalf("EndRevoked = %v, killed %v; want nothing: the pipe already ended", err, admin.killed)
	}
}

func TestALoginNeverPipedIsNeverKilled(t *testing.T) {
	k := newKeys(t)
	g, s, admin, _ := sessionGateway(t, k)

	if _, err := g.Connect(context.Background(), conn("dev", "query"), k.wire); err != nil {
		t.Fatal(err)
	}
	s.revoke("ada", k.user)
	if err := g.EndRevoked(context.Background()); err != nil || len(admin.killed) != 0 {
		t.Fatalf("EndRevoked = %v, killed %v; want nothing: an accepted key query isn't a session", err, admin.killed)
	}
}

func TestAKeysUseIsRecordedOnItsUserAtMostOnceAnHour(t *testing.T) {
	k := newKeys(t)
	g, s, _, _ := sessionGateway(t, k)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	g.Clock = func() time.Time { return now }
	want := "ada " + ssh.FingerprintSHA256(k.user)

	open(t, g, "dev", "c1", k.user)
	open(t, g, "hatch", "c2", k.user)
	now = now.Add(59 * time.Minute)
	open(t, g, "dev", "c3", k.user)
	if got := s.recorded(t, 2); !slices.Equal(got, []string{want}) {
		t.Fatalf("recorded %v within an hour, want only %q", got, want)
	}
	now = now.Add(time.Minute)
	open(t, g, "dev", "c4", k.user)
	if got := s.recorded(t, 2); !slices.Equal(got, []string{want, want}) {
		t.Fatalf("recorded %v, want a second record an hour after the first", got)
	}
}

func TestAWorkspacesMCPKeyRecordsNoUse(t *testing.T) {
	k := newKeys(t)
	g, s, _, _ := sessionGateway(t, k)
	mcpKey := newPublicKey(t)
	s.mcpKeys = []workspace.WorkspaceKey{{Workspace: "dev", Owner: "ada", Line: workspace.HostKeyLine(mcpKey)}}

	open(t, g, "hatch", "c1", mcpKey)
	open(t, g, "hatch", "c2", k.user)
	if got, want := s.recorded(t, 1), []string{"ada " + ssh.FingerprintSHA256(k.user)}; !slices.Equal(got, want) {
		t.Fatalf("recorded %v, want only %v: a workspace's MCP key is no User's key", got, want)
	}
}
