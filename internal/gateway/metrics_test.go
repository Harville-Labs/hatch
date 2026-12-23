package gateway_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/telemetry/telemetrytest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func measured(k keys, s *fakeSandboxes, timeout time.Duration) (*gateway.Gateway, *prometheus.Registry) {
	g := k.gateway(s, timeout)
	reg := prometheus.NewRegistry()
	g.Metrics = gateway.NewMetrics(reg)
	return g, reg
}

func refusals(t *testing.T, reg *prometheus.Registry, target, reason string) float64 {
	t.Helper()
	return telemetrytest.Value(t, reg, "hatch_gateway_login_refusals_total", map[string]string{"target": target, "reason": reason})
}

func TestConnectCountsRefusalsByReasonAndLoginsByTarget(t *testing.T) {
	k := newKeys(t)
	s := &fakeSandboxes{current: k.observation(workspace.Running, true, "10.0.0.7"), users: []workspace.Owner{
		{Name: "ada", Exists: true, Keys: []ssh.PublicKey{k.user}},
	}}
	g, reg := measured(k, s, time.Second)
	g.API = gateway.API{Addr: "hatch-api:22", HostKey: hatchtest.PublicKey(t)}
	stranger := hatchtest.PublicKey(t).Marshal()

	_, _ = g.Connect(context.Background(), conn("dev", "c1"), stranger)
	_, _ = g.Connect(context.Background(), conn("Dev/x", "c2"), k.wire)
	_, _ = g.Connect(context.Background(), conn("dev", "c3"), k.wire)
	_, _ = g.Connect(context.Background(), conn("hatch", "c4"), stranger)
	_, _ = g.Connect(context.Background(), conn("hatch", "c5"), k.wire)

	for _, c := range []struct {
		target, reason string
		want           float64
	}{
		{"workspace", "key_not_authorized", 1},
		{"workspace", "invalid_name", 1},
		{"workspace", "not_found", 0},
		{"api", "key_not_authorized", 1},
	} {
		if got := refusals(t, reg, c.target, c.reason); got != c.want {
			t.Errorf("%s refusals for %s = %v, want %v", c.target, c.reason, got, c.want)
		}
	}
	for _, target := range []string{"workspace", "api"} {
		if got := telemetrytest.Value(t, reg, "hatch_gateway_logins_total", map[string]string{"target": target}); got != 1 {
			t.Errorf("%s logins = %v, want 1", target, got)
		}
	}
}

func TestWakeRecordsItsDurationByResult(t *testing.T) {
	k := newKeys(t)
	ready := &fakeSandboxes{current: k.observation(workspace.Suspended, false, ""), later: []workspace.Observation{
		k.observation(workspace.Running, true, "10.0.0.9"),
	}}
	g, reg := measured(k, ready, time.Second)
	_, _ = g.Connect(context.Background(), conn("dev", "c1"), k.wire)
	if _, err := g.Connect(context.Background(), conn("dev", "c1"), k.wire); err != nil {
		t.Fatal(err)
	}

	stuck := &fakeSandboxes{current: k.observation(workspace.Suspended, false, "")}
	g.Sandboxes = stuck
	g.WakeTimeout = 20 * time.Millisecond
	_, _ = g.Connect(context.Background(), conn("dev", "c2"), k.wire)
	_, _ = g.Connect(context.Background(), conn("dev", "c2"), k.wire)

	for result, want := range map[string]float64{"ready": 1, "timeout": 1, "error": 0} {
		got := telemetrytest.Value(t, reg, "hatch_gateway_wake_duration_seconds", map[string]string{"result": result})
		if got != want {
			t.Errorf("%s wakes = %v, want %v", result, got, want)
		}
	}
	if got := refusals(t, reg, "workspace", "unproven"); got != 2 {
		t.Errorf("unproven offers = %v, want the first offer on each connection", got)
	}
	if got := refusals(t, reg, "workspace", "wake_timeout"); got != 1 {
		t.Errorf("wake_timeout refusals = %v, want 1", got)
	}
}

func TestPipeCallbacksCountOpenSessionsByTarget(t *testing.T) {
	k := newKeys(t)
	g, reg := measured(k, &fakeSandboxes{}, time.Second)
	config := g.PluginConfig()

	config.PipeStartCallback(conn("dev", "c1"))
	config.PipeStartCallback(conn("dev", "c2"))
	config.PipeStartCallback(conn("hatch", "c3"))
	config.PipeErrorCallback(conn("dev", "c1"), io.EOF)

	for target, want := range map[string]float64{"workspace": 1, "api": 1} {
		if got := telemetrytest.Value(t, reg, "hatch_gateway_sessions", map[string]string{"target": target}); got != want {
			t.Errorf("%s sessions = %v, want %v", target, got, want)
		}
	}
}

func TestVerifyHostKeyCountsRefusals(t *testing.T) {
	k := newKeys(t)
	g, reg := measured(k, &fakeSandboxes{}, time.Second)
	g.API = gateway.API{Addr: "hatch-api:22", HostKey: hatchtest.PublicKey(t)}

	_ = g.VerifyHostKey(context.Background(), conn("hatch", "c1"), hatchtest.PublicKey(t).Marshal())

	if got := telemetrytest.Value(t, reg, "hatch_gateway_host_key_refusals_total", map[string]string{"target": "api"}); got != 1 {
		t.Errorf("api host key refusals = %v, want 1", got)
	}
}
