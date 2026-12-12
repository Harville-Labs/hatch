package gateway_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func apiGateway(t *testing.T, k keys) (*gateway.Gateway, *fakeSandboxes) {
	t.Helper()
	s := &fakeSandboxes{users: []workspace.Owner{
		{Name: "ada", Exists: true, Keys: []ssh.PublicKey{k.user}},
		{Name: "bob", Exists: true, Keys: []ssh.PublicKey{newPublicKey(t)}},
	}}
	g := k.gateway(s, time.Second)
	g.API = gateway.API{Addr: "hatch-api.hatch.svc:22", HostKey: newPublicKey(t)}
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

func TestConnectRefusesAnAPILoginWithAKeyNoUserHolds(t *testing.T) {
	k := newKeys(t)
	g, _ := apiGateway(t, k)
	_, err := g.Connect(context.Background(), conn("hatch", "c1"), newPublicKey(t).Marshal())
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
	err := g.VerifyHostKey(context.Background(), conn("hatch", "c2"), newPublicKey(t).Marshal())
	if !errors.Is(err, gateway.ErrAPIHostKey) {
		t.Fatalf("VerifyHostKey(other key) error = %v, want ErrAPIHostKey", err)
	}
	if len(s.pinned) != 0 {
		t.Fatal("the API's host key was pinned on a Sandbox; it must come only from the Secret")
	}
}
