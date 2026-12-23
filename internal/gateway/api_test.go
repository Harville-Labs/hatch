package gateway_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func apiGateway(t *testing.T, k keys) (*gateway.Gateway, *fakeSandboxes) {
	t.Helper()
	s := &fakeSandboxes{users: []workspace.Owner{
		{Name: "ada", Exists: true, Keys: []ssh.PublicKey{k.user}},
		{Name: "bob", Exists: true, Keys: []ssh.PublicKey{hatchtest.PublicKey(t)}},
	}}
	g := k.gateway(s, time.Second)
	g.API = gateway.API{Addr: "hatch-api.hatch.svc:22", HostKey: hatchtest.PublicKey(t)}
	return g, s
}

func TestConnectRoutesTheReservedUserToTheAPIAsTheKeysOwner(t *testing.T) {
	k := newKeys(t)
	g, s := apiGateway(t, k)

	up, err := g.Connect(context.Background(), conn("hatch", "c1"), k.wire)
	if err != nil {
		t.Fatal(err)
	}
	if up.Uri != "tcp://hatch-api.hatch.svc:22" || up.UserName != "ada" {
		t.Fatalf("upstream = %s as %s, want the API as ada", up.Uri, up.UserName)
	}
	if up.GetPrivateKey() == nil {
		t.Fatal("the API upstream doesn't sign in with the gateway's upstream key")
	}
	if s.awaited != 0 || len(s.resumed) != 0 {
		t.Fatal("an API login touched a workspace")
	}
}

func TestConnectRoutesAWorkspacesMCPKeyToTheAPIAsItsOwnerFromThatWorkspace(t *testing.T) {
	k := newKeys(t)
	g, s := apiGateway(t, k)
	mcpKey := hatchtest.PublicKey(t)
	s.mcpKeys = []workspace.WorkspaceKey{{Workspace: "dev", Owner: "ada", Line: workspace.HostKeyLine(mcpKey)}}

	up, err := g.Connect(context.Background(), conn("hatch", "c1"), mcpKey.Marshal())
	if err != nil {
		t.Fatal(err)
	}
	if up.Uri != "tcp://hatch-api.hatch.svc:22" || up.UserName != "ada/dev" {
		t.Fatalf("upstream = %s as %s, want the API as ada/dev", up.Uri, up.UserName)
	}
}

func TestConnectRefusesAWorkspacesMCPKeyForEveryWorkspaceLogin(t *testing.T) {
	k := newKeys(t)
	mcpKey := hatchtest.PublicKey(t)
	for _, target := range []string{"dev", "other"} {
		s := &fakeSandboxes{
			current: k.observation(workspace.Running, true, "10.0.0.7"),
			mcpKeys: []workspace.WorkspaceKey{{Workspace: "dev", Owner: "ada", Line: workspace.HostKeyLine(mcpKey)}},
		}
		_, err := k.gateway(s, time.Second).Connect(context.Background(), conn(target, "c1"), mcpKey.Marshal())
		if !errors.Is(err, workspace.ErrKeyNotAuthorized) {
			t.Fatalf("ssh %s@gateway with dev's MCP key: error = %v, want ErrKeyNotAuthorized", target, err)
		}
		if len(s.resumed) != 0 || s.awaited != 0 {
			t.Fatalf("an MCP key touched workspace %s", target)
		}
	}
}

func TestConnectRefusesAnAPILoginWithAKeyNoUserHolds(t *testing.T) {
	k := newKeys(t)
	g, _ := apiGateway(t, k)
	_, err := g.Connect(context.Background(), conn("hatch", "c1"), hatchtest.PublicKey(t).Marshal())
	if !errors.Is(err, workspace.ErrKeyNotAuthorized) {
		t.Fatalf("Connect error = %v, want ErrKeyNotAuthorized", err)
	}
}

func TestVerifyHostKeyPinsTheAPIToItsConfiguredKey(t *testing.T) {
	k := newKeys(t)
	g, s := apiGateway(t, k)
	if err := g.VerifyHostKey(context.Background(), conn("hatch", "c1"), g.API.HostKey.Marshal()); err != nil {
		t.Fatalf("the API's own host key was refused: %v", err)
	}
	err := g.VerifyHostKey(context.Background(), conn("hatch", "c2"), hatchtest.PublicKey(t).Marshal())
	if !errors.Is(err, gateway.ErrAPIHostKey) {
		t.Fatalf("VerifyHostKey(other key) error = %v, want ErrAPIHostKey", err)
	}
	if len(s.pinned) != 0 {
		t.Fatal("the API's host key was pinned on a Sandbox; it must come only from the Secret")
	}
}
