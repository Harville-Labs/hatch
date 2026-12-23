package workspace_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var connectAt = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func TestConnectingAComputerAddsItsKeyWithAnExpiry(t *testing.T) {
	web := line(hatchtest.PublicKey(t))
	laptop := line(hatchtest.PublicKey(t))
	keys, c, err := workspace.Keys{Lines: []string{web}}.Connect("laptop", laptop, "claude-code 2.1", connectAt, workspace.ComputerTTL)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(keys.Lines, []string{web, laptop}) || len(keys.Computers) != 1 {
		t.Fatalf("keys = %+v", keys)
	}
	if c.Name != "laptop" || c.Origin != "claude-code 2.1" || !c.ExpiresAt.Equal(connectAt.Add(30*24*time.Hour)) {
		t.Errorf("computer = %+v", c)
	}
}

func TestReconnectingAComputerReplacesItsKeyInsteadOfAddingOne(t *testing.T) {
	old, renewed := line(hatchtest.PublicKey(t)), line(hatchtest.PublicKey(t))
	keys, _, _ := workspace.Keys{Lines: []string{line(hatchtest.PublicKey(t))}}.Connect("laptop", old, "a", connectAt, time.Hour)
	keys, c, err := keys.Connect("laptop", renewed, "b", connectAt.Add(time.Minute), workspace.ComputerTTL)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys.Lines) != 2 || slices.Contains(keys.Lines, old) || !slices.Contains(keys.Lines, renewed) || len(keys.Computers) != 1 {
		t.Fatalf("after reconnecting: %+v", keys)
	}
	if !c.ExpiresAt.Equal(connectAt.Add(time.Minute + workspace.ComputerTTL)) {
		t.Errorf("reconnecting didn't renew: %v", c.ExpiresAt)
	}
	again, c, err := keys.Connect("laptop", renewed, "b", connectAt.Add(time.Hour), workspace.ComputerTTL)
	if err != nil || len(again.Lines) != 2 || !c.ExpiresAt.Equal(connectAt.Add(time.Hour+workspace.ComputerTTL)) {
		t.Fatalf("connecting with the same key again = %+v, %+v, %v; want it renewed in place", again, c, err)
	}
}

func TestAnExpiredComputersKeyCantLogInAndGoesAtTheNextConnect(t *testing.T) {
	web, laptop, desk := line(hatchtest.PublicKey(t)), line(hatchtest.PublicKey(t)), line(hatchtest.PublicKey(t))
	keys, _, _ := workspace.Keys{Lines: []string{web}}.Connect("laptop", laptop, "a", connectAt, time.Hour)
	if active := keys.Active(connectAt.Add(59 * time.Minute)); !slices.Contains(active, laptop) {
		t.Fatalf("before its expiry the laptop's key is refused: %q", active)
	}
	if active := keys.Active(connectAt.Add(time.Hour)); !slices.Equal(active, []string{web}) {
		t.Fatalf("at its expiry the active keys are %q; want only the key with no expiry", active)
	}
	keys, _, _ = keys.Connect("desk", desk, "a", connectAt.Add(2*time.Hour), time.Hour)
	if slices.Contains(keys.Lines, laptop) || slices.ContainsFunc(keys.Computers, func(c workspace.Computer) bool { return c.Name == "laptop" }) {
		t.Errorf("the expired laptop is still listed: %+v", keys)
	}
}

func TestConnectRefusesAKeyAddedWithoutAnExpiryAndABadName(t *testing.T) {
	web := line(hatchtest.PublicKey(t))
	if _, _, err := (workspace.Keys{Lines: []string{web}}).Connect("laptop", web, "a", connectAt, time.Hour); !errors.Is(err, workspace.ErrKeyNotAComputers) {
		t.Errorf("connecting the web app's key: %v; want ErrKeyNotAComputers, so a computer can't put an expiry on it", err)
	}
	for _, name := range []string{"", "-laptop", "my laptop", strings.Repeat("x", 64), "a\nb"} {
		if _, _, err := (workspace.Keys{Lines: []string{web}}).Connect(name, line(hatchtest.PublicKey(t)), "a", connectAt, time.Hour); !errors.Is(err, workspace.ErrComputerName) {
			t.Errorf("name %q: %v; want ErrComputerName", name, err)
		}
	}
	if _, _, err := (workspace.Keys{Lines: []string{web}}).Connect("laptop", `command="true" `+line(hatchtest.PublicKey(t)), "a", connectAt, time.Hour); !errors.Is(err, workspace.ErrKeyOptions) {
		t.Errorf("a key with options: %v", err)
	}
}

func TestComputerTTLIsBounded(t *testing.T) {
	for raw, want := range map[string]time.Duration{"": workspace.ComputerTTL, "1h": time.Hour, "2160h": workspace.MaxComputerTTL} {
		if got, err := workspace.ParseComputerTTL(raw); err != nil || got != want {
			t.Errorf("ParseComputerTTL(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	for _, raw := range []string{"59m", "2161h", "never", "-1h"} {
		if _, err := workspace.ParseComputerTTL(raw); !errors.Is(err, workspace.ErrComputerTTL) {
			t.Errorf("ParseComputerTTL(%q): %v; want ErrComputerTTL", raw, err)
		}
	}
}

func TestDisconnectRemovesTheComputerAndItsKey(t *testing.T) {
	web, laptop := line(hatchtest.PublicKey(t)), line(hatchtest.PublicKey(t))
	keys, _, _ := workspace.Keys{Lines: []string{web}}.Connect("laptop", laptop, "a", connectAt, time.Hour)
	after, err := keys.Disconnect("laptop")
	if err != nil || !slices.Equal(after.Lines, []string{web}) || len(after.Computers) != 0 {
		t.Fatalf("Disconnect = %+v, %v", after, err)
	}
	if _, err := keys.Disconnect("desk"); !errors.Is(err, workspace.ErrNoComputer) {
		t.Errorf("disconnecting an unknown computer: %v", err)
	}
}
