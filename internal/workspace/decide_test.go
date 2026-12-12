package workspace_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/netip"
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

func authorizedLine(key ssh.PublicKey) string {
	return string(ssh.MarshalAuthorizedKey(key))
}

func TestDecide(t *testing.T) {
	user := newKey(t)
	stranger := newKey(t)
	podIP := netip.MustParseAddr("10.0.0.7")
	keys := "# team keys\n\n" + authorizedLine(stranger) + authorizedLine(user)

	running := workspace.Observation{
		Exists:         true,
		Labeled:        true,
		AuthorizedKeys: keys,
		Mode:           workspace.Running,
		Ready:          true,
		PodIP:          podIP,
	}
	with := func(edit func(*workspace.Observation)) workspace.Observation {
		o := running
		edit(&o)
		return o
	}

	tests := []struct {
		name string
		obs  workspace.Observation
		key  ssh.PublicKey
		want workspace.Action
	}{
		{"ready workspace connects to its pod", running, user, workspace.Connect{PodIP: podIP}},
		{"missing sandbox is refused", workspace.Observation{}, user, workspace.Refuse{Err: workspace.ErrNotFound}},
		{"unlabeled sandbox is refused", with(func(o *workspace.Observation) { o.Labeled = false }), user, workspace.Refuse{Err: workspace.ErrNotWorkspace}},
		{"unlisted key is refused", running, newKey(t), workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"empty annotation refuses every key", with(func(o *workspace.Observation) { o.AuthorizedKeys = "" }), user, workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"garbage annotation refuses every key", with(func(o *workspace.Observation) { o.AuthorizedKeys = "not a key\n" }), user, workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"key with options does not authorize", with(func(o *workspace.Observation) { o.AuthorizedKeys = `from="10.0.0.0/8" ` + authorizedLine(user) }), user, workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"unlisted key is refused before a suspended workspace wakes", with(func(o *workspace.Observation) { o.Mode = workspace.Suspended }), newKey(t), workspace.Refuse{Err: workspace.ErrKeyNotAuthorized}},
		{"expired workspace is refused", with(func(o *workspace.Observation) { o.Expired = true; o.Ready = false }), user, workspace.Refuse{Err: workspace.ErrExpired}},
		{"expired suspended workspace is refused, not resumed", with(func(o *workspace.Observation) { o.Expired = true; o.Mode = workspace.Suspended }), user, workspace.Refuse{Err: workspace.ErrExpired}},
		{"suspended workspace resumes", with(func(o *workspace.Observation) { o.Mode = workspace.Suspended; o.Ready = false; o.PodIP = netip.Addr{} }), user, workspace.Resume{}},
		{"starting workspace waits", with(func(o *workspace.Observation) { o.Ready = false; o.PodIP = netip.Addr{} }), user, workspace.Wait{}},
		{"ready workspace without a pod IP waits", with(func(o *workspace.Observation) { o.PodIP = netip.Addr{} }), user, workspace.Wait{}},
		{"pod IP before ready waits", with(func(o *workspace.Observation) { o.Ready = false }), user, workspace.Wait{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := workspace.Decide(tt.obs, tt.key)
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

func TestSettled(t *testing.T) {
	tests := []struct {
		action workspace.Action
		want   bool
	}{
		{workspace.Connect{PodIP: netip.MustParseAddr("10.0.0.7")}, true},
		{workspace.Refuse{Err: workspace.ErrExpired}, true},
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
