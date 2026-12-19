package idler_test

import (
	"context"
	"io"
	"log/slog"
	"net/netip"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/idler"
)

const updateAfter = 15 * time.Minute

func outdated(w idle.Workspace) idle.Workspace {
	w.Outdated = true
	return w
}

func TestRoundRestartsOnlyUnusedOutdatedWorkspaces(t *testing.T) {
	tests := []struct {
		name          string
		workspace     idle.Workspace
		report        report
		updateAfter   time.Duration
		wantRestarted []string
		wantSuspended []string
	}{
		{"outdated and unused long enough", outdated(running("dev", 1, "never")), report{idle: updateAfter}, updateAfter, []string{"dev"}, nil},
		{"outdated but unused for less", outdated(running("dev", 1, "never")), report{idle: updateAfter - time.Second}, updateAfter, nil, nil},
		{"outdated with an ssh session", outdated(running("dev", 1, "never")), report{idle: updateAfter, inUse: []idle.Use{idle.UseSSH}}, updateAfter, nil, nil},
		{"outdated with a running task", outdated(running("dev", 1, "never")), report{idle: time.Hour, inUse: []idle.Use{idle.UseTask}}, updateAfter, nil, nil},
		{"outdated with a busy harness", outdated(running("dev", 1, "never")), report{idle: time.Hour, inUse: []idle.Use{idle.UseRemoteControl}}, updateAfter, nil, nil},
		{"current and unused", running("dev", 1, "never"), report{idle: time.Hour}, updateAfter, nil, nil},
		{"outdated with updates off", outdated(running("dev", 1, "never")), report{idle: time.Hour}, 0, nil, nil},
		{"outdated and idle past its timeout sleeps instead", outdated(running("dev", 1, "")), report{idle: limit}, updateAfter, nil, []string{"dev"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: []idle.Workspace{tt.workspace}}
			var probed sync.Map
			i := &idler.Idler{Fleet: f, Probe: probeOf(map[netip.Addr]report{ip(1): tt.report}, &probed), Timeout: limit, UpdateAfter: tt.updateAfter, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.restarted, tt.wantRestarted) || !reflect.DeepEqual(f.suspended, tt.wantSuspended) {
				t.Errorf("restarted %v and suspended %v, want %v and %v", f.restarted, f.suspended, tt.wantRestarted, tt.wantSuspended)
			}
		})
	}
}

func TestRoundRecordsAPendingUpdateWhileTheWorkspaceRuns(t *testing.T) {
	tests := []struct {
		name      string
		workspace idle.Workspace
		want      map[string]string
	}{
		{"an outdated pod is recorded", outdated(running("dev", 1, "never")), map[string]string{"dev": idle.Yes}},
		{"a current pod clears the record", func() idle.Workspace { w := running("dev", 1, "never"); w.UpdatePending = idle.Yes; return w }(), map[string]string{"dev": ""}},
		{"a suspended workspace clears the record", idle.Workspace{Name: "dev", UpdatePending: idle.Yes}, map[string]string{"dev": ""}},
		{"an unchanged record isn't written", func() idle.Workspace { w := outdated(running("dev", 1, "never")); w.UpdatePending = idle.Yes; return w }(), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: []idle.Workspace{tt.workspace}}
			var probed sync.Map
			i := &idler.Idler{Fleet: f, Probe: probeOf(map[netip.Addr]report{ip(1): {}}, &probed), Timeout: limit, UpdateAfter: updateAfter, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.pending, tt.want) {
				t.Errorf("recorded %v, want %v", f.pending, tt.want)
			}
		})
	}
}

func TestARestartedWorkspaceResumesOnceItsPodStopped(t *testing.T) {
	tests := []struct {
		name           string
		workspace      idle.Workspace
		wantResumed    []string
		wantRestarting map[string]string
	}{
		{"stopped", idle.Workspace{Name: "dev", Restarting: true, Stopped: true}, []string{"dev"}, nil},
		{"still stopping", idle.Workspace{Name: "dev", Restarting: true}, nil, nil},
		{"asleep for another reason", idle.Workspace{Name: "dev", Stopped: true}, nil, nil},
		{"woken by someone else first", idle.Workspace{Name: "dev", Running: true, Restarting: true}, nil, map[string]string{"dev": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: []idle.Workspace{tt.workspace}}
			var probed sync.Map
			i := &idler.Idler{Fleet: f, Probe: probeOf(nil, &probed), Timeout: limit, UpdateAfter: updateAfter, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.resumed, tt.wantResumed) || !reflect.DeepEqual(f.restarting, tt.wantRestarting) {
				t.Errorf("resumed %v with restarting records %v, want %v and %v", f.resumed, f.restarting, tt.wantResumed, tt.wantRestarting)
			}
		})
	}
}
