package gateway_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestVerifyHostKeyPinsTheFirstKeyAndThenRequiresIt(t *testing.T) {
	k := newKeys(t)
	s := &fakeSandboxes{current: k.observation(workspace.Running, true, "10.0.0.7")}
	g := k.gateway(s, time.Second)
	host := hatchtest.PublicKey(t)

	if err := g.VerifyHostKey(context.Background(), conn("dev", "c1"), host.Marshal()); err != nil {
		t.Fatalf("first host key error = %v, want it pinned", err)
	}
	if len(s.pinned) != 1 || s.pinned[0] != workspace.HostKeyLine(host) {
		t.Fatalf("pinned %v, want [%s]", s.pinned, workspace.HostKeyLine(host))
	}
	if err := g.VerifyHostKey(context.Background(), conn("dev", "c2"), host.Marshal()); err != nil {
		t.Fatalf("pinned host key error = %v, want it trusted", err)
	}
	err := g.VerifyHostKey(context.Background(), conn("dev", "c3"), hatchtest.PublicKey(t).Marshal())
	if !errors.Is(err, workspace.ErrHostKeyChanged) {
		t.Fatalf("changed host key error = %v, want ErrHostKeyChanged", err)
	}
	if len(s.pinned) != 1 {
		t.Fatalf("pinned %d times, want once", len(s.pinned))
	}
}

func TestVerifyHostKeyRefusesWithoutPinning(t *testing.T) {
	k := newKeys(t)
	host := hatchtest.PublicKey(t).Marshal()
	tests := []struct {
		name string
		user string
		obs  workspace.Observation
		key  []byte
		want error
	}{
		{"username that is not a DNS label", "Dev/../x", k.observation(workspace.Running, true, "10.0.0.7"), host, workspace.ErrInvalidName},
		{"workspace deleted since the login was routed", "dev", workspace.Observation{}, host, workspace.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &fakeSandboxes{current: tt.obs}
			err := k.gateway(s, time.Second).VerifyHostKey(context.Background(), conn(tt.user, "c1"), tt.key)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if len(s.pinned) != 0 {
				t.Fatalf("refused host key was pinned: %v", s.pinned)
			}
		})
	}
}
