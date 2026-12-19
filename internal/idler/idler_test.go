package idler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/idler"
)

const limit = 30 * time.Minute

type fleet struct {
	workspaces []idle.Workspace
	listErr    error

	mu         sync.Mutex
	suspended  []string
	restarted  []string
	resumed    []string
	statuses   map[string]string
	uses       map[string]string
	setups     map[string]string
	pending    map[string]string
	restarting map[string]string
}

func (f *fleet) Workspaces(context.Context) ([]idle.Workspace, error) {
	return f.workspaces, f.listErr
}

func (f *fleet) Suspend(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.suspended = append(f.suspended, name)
	return nil
}

func (f *fleet) Restart(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restarted = append(f.restarted, name)
	return nil
}

func (f *fleet) Resume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resumed = append(f.resumed, name)
	return nil
}

func (f *fleet) Annotate(_ context.Context, name string, annotations map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, records := range map[string]*map[string]string{idle.RemoteControlStatusAnnotation: &f.statuses, idle.InUseAnnotation: &f.uses, idle.SetupStatusAnnotation: &f.setups, idle.UpdatePendingAnnotation: &f.pending, idle.RestartingAnnotation: &f.restarting} {
		if v, ok := annotations[key]; ok {
			if *records == nil {
				*records = map[string]string{}
			}
			(*records)[name] = v
		}
	}
	return nil
}

type report struct {
	idle          time.Duration
	remoteControl map[string]string
	inUse         []idle.Use
	setup         string
	err           error
}

func probeOf(reports map[netip.Addr]report, probed *sync.Map) idler.Probe {
	return func(_ context.Context, addr netip.AddrPort) (idle.Report, error) {
		probed.Store(addr, true)
		r, ok := reports[addr.Addr()]
		if !ok {
			return idle.Report{}, errors.New("connection refused")
		}
		return idle.Report{IdleSeconds: int64(r.idle / time.Second), RemoteControl: r.remoteControl, InUse: r.inUse, Setup: r.setup}, r.err
	}
}

func ip(last byte) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, 0, last}) }

func running(name string, last byte, timeout string) idle.Workspace {
	return idle.Workspace{Name: name, Running: true, PodIP: ip(last), Timeout: timeout}
}

func TestRound(t *testing.T) {
	tests := []struct {
		name          string
		workspaces    []idle.Workspace
		reports       map[netip.Addr]report
		wantSuspended []string
		wantProbed    []string
	}{
		{
			"idle past the default limit",
			[]idle.Workspace{running("dev", 1, "")},
			map[netip.Addr]report{ip(1): {idle: limit}},
			[]string{"dev"}, []string{"dev"},
		},
		{
			"idle under the default limit",
			[]idle.Workspace{running("dev", 1, "")},
			map[netip.Addr]report{ip(1): {idle: limit - time.Second}},
			nil, []string{"dev"},
		},
		{
			"its own timeout overrides the default",
			[]idle.Workspace{running("dev", 1, "20s")},
			map[netip.Addr]report{ip(1): {idle: 20 * time.Second}},
			[]string{"dev"}, []string{"dev"},
		},
		{
			"a workspace that doesn't answer stays running",
			[]idle.Workspace{running("dev", 1, "")},
			nil,
			nil, []string{"dev"},
		},
		{
			"a workspace whose report is bad stays running",
			[]idle.Workspace{running("dev", 1, "")},
			map[netip.Addr]report{ip(1): {idle: 99 * time.Hour, err: idler.ErrReport}},
			nil, []string{"dev"},
		},
		{
			"an opted-out workspace is probed and never suspended",
			[]idle.Workspace{running("dev", 1, "never")},
			map[netip.Addr]report{ip(1): {idle: 99 * time.Hour}},
			nil, []string{"dev"},
		},
		{
			"a workspace with an invalid timeout is probed and never suspended",
			[]idle.Workspace{running("dev", 1, "soon")},
			map[netip.Addr]report{ip(1): {idle: 99 * time.Hour}},
			nil, []string{"dev"},
		},
		{
			"an idle Remote Control workspace is suspended",
			[]idle.Workspace{remote("dev", 1, "claude=connected", "claude")},
			map[netip.Addr]report{ip(1): {idle: limit, remoteControl: map[string]string{"claude": "connected"}}},
			[]string{"dev"}, []string{"dev"},
		},
		{
			"a Remote Control workspace someone drives stays running",
			[]idle.Workspace{remote("dev", 1, "claude=connected", "claude")},
			map[netip.Addr]report{ip(1): {idle: 0, remoteControl: map[string]string{"claude": "connected"}, inUse: []idle.Use{idle.UseRemoteControl}}},
			nil, []string{"dev"},
		},
		{
			"a suspended workspace is never probed",
			[]idle.Workspace{{Name: "dev", PodIP: ip(1)}},
			map[netip.Addr]report{ip(1): {idle: 99 * time.Hour}},
			nil, nil,
		},
		{
			"a workspace without a running pod is never probed",
			[]idle.Workspace{{Name: "dev", Running: true}},
			nil,
			nil, nil,
		},
		{
			"a report only suspends the workspace whose pod sent it",
			[]idle.Workspace{running("busy", 1, ""), running("liar", 2, "")},
			map[netip.Addr]report{ip(1): {idle: 0}, ip(2): {idle: 99 * time.Hour}},
			[]string{"liar"}, []string{"busy", "liar"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: tt.workspaces}
			var probed sync.Map
			i := &idler.Idler{Fleet: f, Probe: probeOf(tt.reports, &probed), Timeout: limit, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			slices.Sort(f.suspended)
			if !reflect.DeepEqual(f.suspended, tt.wantSuspended) {
				t.Errorf("suspended %v, want %v", f.suspended, tt.wantSuspended)
			}
			var gotProbed []string
			for _, w := range tt.workspaces {
				if _, ok := probed.Load(netip.AddrPortFrom(w.PodIP, idle.Port)); ok {
					gotProbed = append(gotProbed, w.Name)
				}
			}
			if !reflect.DeepEqual(gotProbed, tt.wantProbed) {
				t.Errorf("probed %v, want %v", gotProbed, tt.wantProbed)
			}
		})
	}
}

func remote(name string, last byte, status string, harnesses ...string) idle.Workspace {
	w := running(name, last, "")
	w.RemoteControl, w.RemoteControlStatus = harnesses, status
	return w
}

func TestRoundRecordsRemoteControlStatus(t *testing.T) {
	tests := []struct {
		name          string
		workspace     idle.Workspace
		report        *report
		wantStatuses  map[string]string
		wantSuspended []string
	}{
		{
			"an idle Remote Control workspace is recorded and suspended",
			remote("dev", 1, "", "claude", "codex"),
			&report{idle: 99 * time.Hour, remoteControl: map[string]string{"claude": "connected", "codex": "waiting-login"}},
			map[string]string{"dev": "claude=connected,codex=waiting-login"}, []string{"dev"},
		},
		{
			"an unchanged status isn't patched",
			remote("dev", 1, "claude=connected", "claude"),
			&report{remoteControl: map[string]string{"claude": "connected"}},
			nil, nil,
		},
		{
			"a hostile report keeps only the workspace's harnesses in known states",
			remote("dev", 1, "", "claude"),
			&report{remoteControl: map[string]string{"claude": "pwned", "codex": "connected", "other": "connected"}},
			nil, nil,
		},
		{
			"a report without the harness clears its old status",
			remote("dev", 1, "claude=connected", "claude"),
			&report{},
			map[string]string{"dev": ""}, nil,
		},
		{
			"a workspace that doesn't answer keeps its status",
			remote("dev", 1, "claude=starting", "claude"),
			nil,
			nil, nil,
		},
		{
			"a suspended workspace loses its status",
			idle.Workspace{Name: "dev", RemoteControl: []string{"claude"}, RemoteControlStatus: "claude=connected"},
			nil,
			map[string]string{"dev": ""}, nil,
		},
		{
			"a workspace that stopped running Remote Control loses its status",
			idle.Workspace{Name: "dev", Running: true, PodIP: ip(1), Timeout: "never", RemoteControlStatus: "claude=connected"},
			&report{},
			map[string]string{"dev": ""}, nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: []idle.Workspace{tt.workspace}}
			reports := map[netip.Addr]report{}
			if tt.report != nil {
				reports[ip(1)] = *tt.report
			}
			i := &idler.Idler{Fleet: f, Probe: probeOf(reports, &sync.Map{}), Timeout: limit, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.statuses, tt.wantStatuses) {
				t.Errorf("statuses %v, want %v", f.statuses, tt.wantStatuses)
			}
			if !reflect.DeepEqual(f.suspended, tt.wantSuspended) {
				t.Errorf("suspended %v, want %v", f.suspended, tt.wantSuspended)
			}
		})
	}
}

func TestRoundRecordsWhatAWorkspaceIsInUseBy(t *testing.T) {
	inUse := func(w idle.Workspace, value string) idle.Workspace {
		w.InUse = value
		return w
	}
	tests := []struct {
		name      string
		workspace idle.Workspace
		report    *report
		want      map[string]string
	}{
		{"its uses", running("dev", 1, ""), &report{inUse: []idle.Use{idle.UseSSH, idle.UseRemoteControl}}, map[string]string{"dev": "ssh,remote-control"}},
		{"unchanged uses aren't patched", inUse(running("dev", 1, ""), "ssh"), &report{inUse: []idle.Use{idle.UseSSH}}, nil},
		{"a hostile report keeps only known uses", running("dev", 1, ""), &report{inUse: []idle.Use{"root", idle.UseTask}}, map[string]string{"dev": "task"}},
		{"an idle workspace loses its uses", inUse(running("dev", 1, ""), "ssh"), &report{idle: time.Minute}, map[string]string{"dev": ""}},
		{"a workspace that doesn't answer keeps its uses", inUse(running("dev", 1, ""), "ssh"), nil, nil},
		{"a suspended workspace loses its uses", idle.Workspace{Name: "dev", InUse: "ssh"}, nil, map[string]string{"dev": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: []idle.Workspace{tt.workspace}}
			reports := map[netip.Addr]report{}
			if tt.report != nil {
				reports[ip(1)] = *tt.report
			}
			i := &idler.Idler{Fleet: f, Probe: probeOf(reports, &sync.Map{}), Timeout: limit, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.uses, tt.want) {
				t.Errorf("uses %v, want %v", f.uses, tt.want)
			}
		})
	}
}

func TestRoundReportsAListError(t *testing.T) {
	f := &fleet{listErr: errors.New("forbidden")}
	i := &idler.Idler{Fleet: f, Probe: probeOf(nil, &sync.Map{}), Timeout: limit, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
	if err := i.Round(context.Background()); err == nil {
		t.Fatal("Round succeeded although listing workspaces failed")
	}
}

func preparing(status string) idle.Workspace {
	w := running("dev", 1, "never")
	w.Setup, w.SetupStatus = true, status
	return w
}

func TestRoundRecordsSetupStatus(t *testing.T) {
	tests := []struct {
		name       string
		workspace  idle.Workspace
		report     *report
		wantSetups map[string]string
	}{
		{"a workspace that never sleeps is probed for its setup", preparing(""), &report{setup: "cloning"}, map[string]string{"dev": "cloning"}},
		{"an unchanged status isn't patched", preparing("ready"), &report{setup: "ready"}, nil},
		{"an unknown state from the workspace clears the status", preparing("cloning"), &report{setup: "pwned"}, map[string]string{"dev": ""}},
		{"a workspace that doesn't answer keeps its status", preparing("setting-up"), nil, nil},
		{"a suspended workspace loses its status", idle.Workspace{Name: "dev", Setup: true, SetupStatus: "clone-failed"}, nil, map[string]string{"dev": ""}},
		{"a workspace without setup is never asked", running("dev", 1, "never"), &report{setup: "ready"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fleet{workspaces: []idle.Workspace{tt.workspace}}
			reports := map[netip.Addr]report{}
			if tt.report != nil {
				reports[ip(1)] = *tt.report
			}
			i := &idler.Idler{Fleet: f, Probe: probeOf(reports, &sync.Map{}), Timeout: limit, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: idler.NewMetrics(prometheus.NewRegistry())}
			if err := i.Round(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.setups, tt.wantSetups) {
				t.Errorf("setup statuses %v, want %v", f.setups, tt.wantSetups)
			}
		})
	}
}
