package gateway_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/tg123/sshpiper/libplugin"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

type fakeSandboxes struct {
	current workspace.Observation
	later   []workspace.Observation
	resumed []workspace.Name
	awaited int
	pinned  []string
	users   []workspace.Owner
	owners  map[workspace.Name]workspace.Name
	mcpKeys []workspace.WorkspaceKey

	mu   sync.Mutex
	used []string
}

func (f *fakeSandboxes) Grants(context.Context) (workspace.Grants, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return workspace.Grants{Users: slices.Clone(f.users), Workspaces: maps.Clone(f.owners), MCPKeys: f.mcpKeys}, nil
}

func (f *fakeSandboxes) RecordUse(_ context.Context, user workspace.Name, fingerprint string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.used = append(f.used, string(user)+" "+fingerprint)
	return nil
}

func (f *fakeSandboxes) PinHostKey(_ context.Context, _ workspace.Name, line string) error {
	f.pinned = append(f.pinned, line)
	f.current.HostKey = workspace.HostKeyPin{Pinned: true, Line: line}
	return nil
}

func (f *fakeSandboxes) Observe(context.Context, workspace.Name) (workspace.Observation, error) {
	return f.current, nil
}

func (f *fakeSandboxes) Resume(_ context.Context, name workspace.Name) error {
	f.resumed = append(f.resumed, name)
	return nil
}

func (f *fakeSandboxes) Await(ctx context.Context, _ workspace.Name, done func(workspace.Observation) bool) (workspace.Observation, error) {
	f.awaited++
	for len(f.later) > 0 {
		f.current, f.later = f.later[0], f.later[1:]
		if done(f.current) {
			return f.current, nil
		}
	}
	<-ctx.Done()
	return f.current, ctx.Err()
}

type keys struct {
	user     ssh.PublicKey
	wire     []byte
	upstream []byte
}

func newPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newKeys(t *testing.T) keys {
	t.Helper()
	user := newPublicKey(t)
	return keys{user: user, wire: user.Marshal(), upstream: []byte("upstream private key bytes")}
}

func (k keys) gateway(s *fakeSandboxes, timeout time.Duration) *gateway.Gateway {
	return &gateway.Gateway{Sandboxes: s, WakeTimeout: timeout, UpstreamKey: k.upstream, Metrics: gateway.NewMetrics(prometheus.NewRegistry())}
}

func (k keys) observation(mode workspace.Mode, ready bool, ip string) workspace.Observation {
	o := workspace.Observation{
		Exists:  true,
		Labeled: true,
		Owner:   workspace.Owner{Name: "ada", Exists: true, Keys: []ssh.PublicKey{k.user}},
		Mode:    mode,
		Ready:   ready,
	}
	if ip != "" {
		o.PodIP = netip.MustParseAddr(ip)
	}
	return o
}

func conn(user, id string) libplugin.ConnMetadata {
	return &libplugin.ConnMeta{UserName: user, UniqId: id}
}

func TestConnectRoutesReadyWorkspaceToItsPod(t *testing.T) {
	k := newKeys(t)
	s := &fakeSandboxes{current: k.observation(workspace.Running, true, "10.0.0.7")}

	up, err := k.gateway(s, time.Second).Connect(context.Background(), conn("dev", "c1"), k.wire)
	if err != nil {
		t.Fatal(err)
	}
	if up.Uri != "tcp://10.0.0.7:2222" || up.UserName != "hatch" {
		t.Fatalf("upstream = %s as %s, want tcp://10.0.0.7:2222 as hatch", up.Uri, up.UserName)
	}
	if string(up.GetPrivateKey().GetPrivateKey()) != string(k.upstream) {
		t.Fatal("upstream does not sign in with the gateway's upstream key")
	}
	if len(s.resumed) != 0 || s.awaited != 0 {
		t.Fatalf("ready workspace was resumed %d times and awaited %d times, want neither", len(s.resumed), s.awaited)
	}
}

func TestConnectUsesBracketedIPv6Address(t *testing.T) {
	k := newKeys(t)
	s := &fakeSandboxes{current: k.observation(workspace.Running, true, "fd00::7")}

	up, err := k.gateway(s, time.Second).Connect(context.Background(), conn("dev", "c1"), k.wire)
	if err != nil {
		t.Fatal(err)
	}
	if up.Uri != "tcp://[fd00::7]:2222" {
		t.Fatalf("upstream = %s, want tcp://[fd00::7]:2222", up.Uri)
	}
}

func TestConnectWakesSuspendedWorkspace(t *testing.T) {
	k := newKeys(t)
	s := &fakeSandboxes{
		current: k.observation(workspace.Suspended, false, ""),
		later: []workspace.Observation{
			k.observation(workspace.Suspended, false, ""),
			k.observation(workspace.Running, false, ""),
			k.observation(workspace.Running, false, "10.0.0.9"),
			k.observation(workspace.Running, true, "10.0.0.9"),
		},
	}

	g := k.gateway(s, time.Second)

	if _, err := g.Connect(context.Background(), conn("dev", "c1"), k.wire); !errors.Is(err, gateway.ErrUnproven) {
		t.Fatalf("first offer error = %v, want ErrUnproven", err)
	}
	if len(s.resumed) != 0 {
		t.Fatalf("first offer resumed %v before the key was proven", s.resumed)
	}
	up, err := g.Connect(context.Background(), conn("dev", "c1"), k.wire)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.resumed) != 1 || s.resumed[0] != "dev" {
		t.Fatalf("resumed %v, want [dev]", s.resumed)
	}
	if up.Uri != "tcp://10.0.0.9:2222" {
		t.Fatalf("upstream = %s, want the woken pod tcp://10.0.0.9:2222", up.Uri)
	}
}

func TestConnectTimesOutWhenWorkspaceNeverBecomesReady(t *testing.T) {
	k := newKeys(t)
	s := &fakeSandboxes{current: k.observation(workspace.Suspended, false, "")}

	g := k.gateway(s, 20*time.Millisecond)

	_, _ = g.Connect(context.Background(), conn("dev", "c1"), k.wire)
	_, err := g.Connect(context.Background(), conn("dev", "c1"), k.wire)
	if !errors.Is(err, gateway.ErrWakeTimeout) {
		t.Fatalf("error = %v, want ErrWakeTimeout", err)
	}
}

func TestConnectRefusesWithoutWaking(t *testing.T) {
	k := newKeys(t)
	stranger := newPublicKey(t)
	tests := []struct {
		name string
		user string
		obs  workspace.Observation
		key  []byte
		want error
	}{
		{"username that is not a DNS label", "Dev/../x", k.observation(workspace.Running, true, "10.0.0.7"), k.wire, workspace.ErrInvalidName},
		{"missing workspace", "dev", workspace.Observation{}, k.wire, workspace.ErrNotFound},
		{"unlisted key on a suspended workspace", "dev", k.observation(workspace.Suspended, false, ""), stranger.Marshal(), workspace.ErrKeyNotAuthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &fakeSandboxes{current: tt.obs}
			_, err := k.gateway(s, time.Second).Connect(context.Background(), conn(tt.user, "c1"), tt.key)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if len(s.resumed) != 0 {
				t.Fatalf("refused login resumed %v", s.resumed)
			}
		})
	}
}

func TestConnectWakesOnlyAfterTheSameKeyIsOfferedTwiceInARow(t *testing.T) {
	k := newKeys(t)
	other := newPublicKey(t).Marshal()
	tests := []struct {
		name   string
		offers []libplugin.ConnMetadata
		keys   [][]byte
	}{
		{"one unsigned query", []libplugin.ConnMetadata{conn("dev", "c1")}, [][]byte{k.wire}},
		{"queries for the key on two connections", []libplugin.ConnMetadata{conn("dev", "c1"), conn("dev", "c2")}, [][]byte{k.wire, k.wire}},
		{"another key queried in between evicts sshpiperd's cache", []libplugin.ConnMetadata{conn("dev", "c1"), conn("dev", "c1"), conn("dev", "c1")}, [][]byte{k.wire, other, k.wire}},
		{"another username queried in between", []libplugin.ConnMetadata{conn("dev", "c1"), conn("other", "c1"), conn("dev", "c1")}, [][]byte{k.wire, k.wire, k.wire}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &fakeSandboxes{current: k.observation(workspace.Suspended, false, "")}
			g := k.gateway(s, time.Second)
			for i, c := range tt.offers {
				_, err := g.Connect(context.Background(), c, tt.keys[i])
				if c.User() == "dev" && !errors.Is(err, gateway.ErrUnproven) && !errors.Is(err, workspace.ErrKeyNotAuthorized) {
					t.Fatalf("offer %d error = %v, want a refusal", i, err)
				}
			}
			if len(s.resumed) != 0 {
				t.Fatalf("resumed %v without a proven key", s.resumed)
			}
		})
	}
}

func TestConnectRefusesWorkspaceThatExpiresWhileStarting(t *testing.T) {
	k := newKeys(t)
	expired := k.observation(workspace.Running, false, "")
	expired.Expired = true
	s := &fakeSandboxes{
		current: k.observation(workspace.Running, false, ""),
		later:   []workspace.Observation{expired},
	}

	_, err := k.gateway(s, time.Second).Connect(context.Background(), conn("dev", "c1"), k.wire)
	if !errors.Is(err, workspace.ErrExpired) {
		t.Fatalf("error = %v, want ErrExpired", err)
	}
}
