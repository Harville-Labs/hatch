package workspace_test

import (
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestKeyCaller(t *testing.T) {
	ada, bob, shared, dev, orphan := hatchtest.PublicKey(t), hatchtest.PublicKey(t), hatchtest.PublicKey(t), hatchtest.PublicKey(t), hatchtest.PublicKey(t)
	users := []workspace.Owner{
		{Name: "ada", Exists: true, Keys: []ssh.PublicKey{ada, shared}},
		{Name: "bob", Exists: true, Keys: []ssh.PublicKey{bob, shared}},
	}
	workspaces := []workspace.WorkspaceKey{
		{Workspace: "dev", Owner: "ada", Line: workspace.HostKeyLine(dev)},
		{Workspace: "lost", Owner: "eve", Line: workspace.HostKeyLine(orphan)},
		{Workspace: "opts", Owner: "ada", Line: `command="true" ` + workspace.HostKeyLine(bob)},
	}
	cases := []struct {
		name string
		key  ssh.PublicKey
		want workspace.Caller
		err  error
	}{
		{"a User's key speaks for that User", bob, workspace.Caller{User: "bob"}, nil},
		{"a workspace's key speaks for its owner, from that workspace", dev, workspace.Caller{User: "ada", Workspace: "dev"}, nil},
		{"a workspace whose owner has no User speaks for no one", orphan, workspace.Caller{}, workspace.ErrKeyNotAuthorized},
		{"an unknown key speaks for no one", hatchtest.PublicKey(t), workspace.Caller{}, workspace.ErrKeyNotAuthorized},
		{"a key two Users list speaks for neither", shared, workspace.Caller{}, workspace.ErrKeyShared},
	}
	for _, c := range cases {
		got, err := workspace.KeyCaller(users, workspaces, c.key)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: KeyCaller = %+v, %v; want %+v, %v", c.name, got, err, c.want, c.err)
		}
	}
}

func TestParseCallerReadsWhatStringWrites(t *testing.T) {
	for _, c := range []workspace.Caller{{User: "ada"}, {User: "ada", Workspace: "dev-2"}} {
		if got, err := workspace.ParseCaller(c.String()); err != nil || got != c {
			t.Errorf("ParseCaller(%q) = %+v, %v; want %+v", c.String(), got, err, c)
		}
	}
	for _, s := range []string{"", "Ada", "ada/", "/dev", "ada/dev/x", "ada/Dev"} {
		if _, err := workspace.ParseCaller(s); !errors.Is(err, workspace.ErrInvalidName) {
			t.Errorf("ParseCaller(%q) error = %v, want ErrInvalidName", s, err)
		}
	}
}
