package idler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/idler"
	"github.com/Harville-Labs/hatch/internal/telemetry/telemetrytest"
)

func measuredIdler(f *fleet, reports map[netip.Addr]report) (*idler.Idler, *prometheus.Registry) {
	reg := prometheus.NewRegistry()
	return &idler.Idler{Fleet: f, Probe: probeOf(reports, &sync.Map{}), Timeout: limit,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(reg)}, reg
}

func TestRoundCountsSuspensionsUnansweredReportsAndRounds(t *testing.T) {
	f := &fleet{workspaces: []idle.Workspace{running("idle", 1, ""), running("silent", 2, ""), running("busy", 3, "")}}
	i, reg := measuredIdler(f, map[netip.Addr]report{ip(1): {idle: time.Hour}, ip(3): {idle: 0}})

	if err := i.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.listErr = errors.New("forbidden")
	_ = i.Round(context.Background())

	for _, c := range []struct {
		name   string
		labels map[string]string
		want   float64
	}{
		{"hatch_idler_suspensions_total", map[string]string{"result": "suspended"}, 1},
		{"hatch_idler_suspensions_total", map[string]string{"result": "error"}, 0},
		{"hatch_idler_unanswered_reports_total", map[string]string{}, 1},
		{"hatch_idler_rounds_total", map[string]string{"result": "ok"}, 1},
		{"hatch_idler_rounds_total", map[string]string{"result": "error"}, 1},
	} {
		if got := telemetrytest.Value(t, reg, c.name, c.labels); got != c.want {
			t.Errorf("%s%v = %v, want %v", c.name, c.labels, got, c.want)
		}
	}
}

func TestStalledFailsOnlyWhenNoRoundFinishedInTime(t *testing.T) {
	i, _ := measuredIdler(&fleet{}, nil)
	started := time.Now()

	if err := i.Stalled(started, time.Minute)(context.Background()); err != nil {
		t.Fatalf("a just-started idler is stalled: %v", err)
	}
	if err := i.Stalled(started.Add(-2*time.Minute), time.Minute)(context.Background()); err == nil {
		t.Fatal("an idler with no round in two minutes is live, want stalled")
	}
	if err := i.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := i.Stalled(started.Add(-2*time.Minute), time.Minute)(context.Background()); err != nil {
		t.Fatalf("an idler that just finished a round is stalled: %v", err)
	}
}
