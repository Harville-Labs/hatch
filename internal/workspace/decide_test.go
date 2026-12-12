package workspace_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

func newKey(t *testing.T) ssh.PublicKey {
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

func TestDecide(t *testing.T) {
	user := newKey(t)
	stranger := newKey(t)
	podIP := netip.MustParseAddr("10.0.0.7")

	running := workspace.Observation{
		Exists:  true,
		Labeled: true,
		Owner:   workspace.Owner{Name: "ada", Exists: true, Keys: []ssh.PublicKey{stranger, user}},
		Mode:    workspace.Running,
		Ready:   true,
		PodIP:   podIP,
	}
	with := func(edit func(*workspace.Observation)) workspace.Observation {
		o := running
		edit(&o)
		return o
	}
	suspended := with(func(o *workspace.Observation) { o.Mode = workspace.Suspended; o.Ready = false; o.PodIP = netip.Addr{} })
	signed := workspace.Login{Key: user, Proven: true}
	queried := workspace.Login{Key: user}

	tests := []struct {
		name  string
		obs   workspace.Observation
		login workspace.Login
		want  workspace.Action
	}{
		{"ready workspace connects to its pod", running, signed, workspace.Connect{PodIP: podIP}},
		{"ready workspace connects before the key is proven", running, queried, workspace.Connect{PodIP: podIP}},
		{"missing sandbox is refused", workspace.Observation{}, signed, workspace.Refuse{Err: workspace.ErrNotFound}},
		{"unlabeled sandbox is refused", with(func(o *workspace.Observation) { o.Labeled = false }), signed, workspace.Refuse{Err: workspace.ErrNotWorkspace}},
		{"sandbox without an owner is refused", with(func(o *workspace.Observation) { o.Owner = workspace.Owner{} }), signed, workspace.Refuse{Err: workspace.ErrNoOwner}},
		{"owner without a User object is refused", with(func(o *workspace.Observation) { o.Owner = workspace.Owner{Name: "ada"} }), signed, workspace.Refuse{Err: workspace.ErrOwnerNotFound}},
		{"key of another user is refused", running, workspace.Login{Key: newKey(t), Proven: true}, workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"owner with no keys refuses every key", with(func(o *workspace.Observation) { o.Owner.Keys = nil }), signed, workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"key of another user is refused before a suspended workspace wakes", suspended, workspace.Login{Key: newKey(t), Proven: true}, workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"expired workspace is refused", with(func(o *workspace.Observation) { o.Expired = true; o.Ready = false }), signed, workspace.Refuse{Err: workspace.ErrExpired}},
		{"expired suspended workspace is refused, not resumed", with(func(o *workspace.Observation) { o.Expired = true; o.Mode = workspace.Suspended }), signed, workspace.Refuse{Err: workspace.ErrExpired}},
		{"suspended workspace resumes for a proven key", suspended, signed, workspace.Resume{}},
		{"suspended workspace asks an unproven key for a signature instead of waking", suspended, queried, workspace.Prove{}},
		{"starting workspace waits", with(func(o *workspace.Observation) { o.Ready = false; o.PodIP = netip.Addr{} }), signed, workspace.Wait{}},
		{"ready workspace without a pod IP waits", with(func(o *workspace.Observation) { o.PodIP = netip.Addr{} }), signed, workspace.Wait{}},
		{"pod IP before ready waits", with(func(o *workspace.Observation) { o.Ready = false }), signed, workspace.Wait{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := workspace.Decide(tt.obs, tt.login)
			if refuse, ok := tt.want.(workspace.Refuse); ok {
				gotRefuse, ok := got.(workspace.Refuse)
				if !ok || !errors.Is(gotRefuse.Err, refuse.Err) {
					t.Fatalf("Decide = %#v, want refusal with %v", got, refuse.Err)
				}
				return
			}
			if got != tt.want {
				t.Fatalf("Decide = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestParseKeys(t *testing.T) {
	first := newKey(t)
	second := newKey(t)
	line := func(k ssh.PublicKey) string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) }

	got := workspace.ParseKeys([]string{
		line(first) + " ada@laptop",
		"not a key",
		`from="10.0.0.0/8" ` + line(newKey(t)),
		line(newKey(t)) + "\n" + line(newKey(t)),
		"",
		line(second),
	})
	if len(got) != 2 || !bytes.Equal(got[0].Marshal(), first.Marshal()) || !bytes.Equal(got[1].Marshal(), second.Marshal()) {
		t.Fatalf("ParseKeys kept %d keys, want only the two well-formed lines without options", len(got))
	}
}

func TestSettled(t *testing.T) {
	tests := []struct {
		action workspace.Action
		want   bool
	}{
		{workspace.Connect{PodIP: netip.MustParseAddr("10.0.0.7")}, true},
		{workspace.Refuse{Err: workspace.ErrExpired}, true},
		{workspace.Prove{}, true},
		{workspace.Resume{}, false},
		{workspace.Wait{}, false},
	}
	for _, tt := range tests {
		if got := workspace.Settled(tt.action); got != tt.want {
			t.Errorf("Settled(%#v) = %v, want %v", tt.action, got, tt.want)
		}
	}
}

func TestParseName(t *testing.T) {
	valid := []string{"dev", "a", "0", "my-workspace-2", "a23456789012345678901234567890123456789012345678901234567890123"}
	for _, s := range valid {
		if got, err := workspace.ParseName(s); err != nil || string(got) != s {
			t.Errorf("ParseName(%q) = %q, %v; want it accepted", s, got, err)
		}
	}
	invalid := []string{"", "Dev", "-dev", "dev-", "dev.example", "dev_1", "../dev", "dev/x", "a234567890123456789012345678901234567890123456789012345678901234"}
	for _, s := range invalid {
		if _, err := workspace.ParseName(s); !errors.Is(err, workspace.ErrInvalidName) {
			t.Errorf("ParseName(%q) error = %v, want ErrInvalidName", s, err)
		}
	}
}

func TestKeyOwner(t *testing.T) {
	ada, bob, shared := newKey(t), newKey(t), newKey(t)
	users := []workspace.Owner{
		{Name: "ada", Exists: true, Keys: []ssh.PublicKey{ada, shared}},
		{Name: "bob", Exists: true, Keys: []ssh.PublicKey{bob, shared}},
	}
	if got, err := workspace.KeyOwner(users, bob); err != nil || got != "bob" {
		t.Fatalf("KeyOwner(bob's key) = %q, %v; want bob", got, err)
	}
	if _, err := workspace.KeyOwner(users, newKey(t)); !errors.Is(err, workspace.ErrKeyNotAuthorized) {
		t.Fatalf("KeyOwner(unknown key) error = %v, want ErrKeyNotAuthorized", err)
	}
	if _, err := workspace.KeyOwner(users, shared); !errors.Is(err, workspace.ErrKeyShared) {
		t.Fatalf("KeyOwner(shared key) error = %v, want ErrKeyShared", err)
	}
}
