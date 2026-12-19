package idler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

const maxReport = 1 << 10

var ErrReport = errors.New("workspace activity report is not a JSON object with a non-negative idleSeconds")

type Fleet interface {
	Workspaces(ctx context.Context) ([]idle.Workspace, error)
	Suspend(ctx context.Context, name string) error
	// Restart suspends the workspace and sets its idle.RestartingAnnotation.
	Restart(ctx context.Context, name string) error
	// Resume runs the workspace and removes its idle.RestartingAnnotation.
	Resume(ctx context.Context, name string) error
	// Annotate sets each of the workspace's annotations, and removes those whose value is empty.
	Annotate(ctx context.Context, name string, annotations map[string]string) error
}

// Probe reads the activity report of the workspace serving addr.
type Probe func(ctx context.Context, addr netip.AddrPort) (idle.Report, error)

// Idler's UpdateAfter is how long an outdated workspace must go unused
// before it restarts onto its new images; 0 never restarts one.
type Idler struct {
	Fleet       Fleet
	Probe       Probe
	Timeout     time.Duration
	UpdateAfter time.Duration
	Log         *slog.Logger
	Metrics     *Metrics

	lastRound atomic.Int64
}

func (i *Idler) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := i.Round(ctx); err != nil {
			i.Log.Error("list workspaces", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Round checks every workspace once and suspends those idle past their limit.
// A workspace that doesn't answer is left running.
func (i *Idler) Round(ctx context.Context) error {
	err := i.round(ctx)
	now := time.Now()
	i.lastRound.Store(now.UnixNano())
	i.Metrics.lastRound.Set(float64(now.Unix()))
	i.Metrics.rounds.WithLabelValues(result(err, "ok")).Inc()
	return err
}

func (i *Idler) round(ctx context.Context) error {
	workspaces, err := i.Fleet.Workspaces(ctx)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	for _, w := range workspaces {
		wg.Go(func() { i.check(ctx, w) })
	}
	wg.Wait()
	return nil
}

// Stalled reports an error when no round has finished within stall, so a
// liveness probe restarts an idler whose loop hangs. Before the first round
// finishes, it measures from since.
func (i *Idler) Stalled(since time.Time, stall time.Duration) func(context.Context) error {
	return func(context.Context) error {
		last := since
		if n := i.lastRound.Load(); n != 0 {
			last = time.Unix(0, n)
		}
		if age := time.Since(last); age > stall {
			return fmt.Errorf("no round finished in %s", age.Round(time.Second))
		}
		return nil
	}
}

// check reads a running workspace's report, records its Remote Control
// status, its setup status, what it is in use by and whether an update is
// pending, then takes its idle.Next step. A workspace that isn't running loses
// those records, and one the idler restarted resumes once its pod stops.
func (i *Idler) check(ctx context.Context, w idle.Workspace) {
	log := i.Log.With("workspace", w.Name)
	if !w.Running || !w.PodIP.IsValid() {
		i.record(ctx, log, w, records{})
		i.take(ctx, log, idle.Next(w, idle.Report{}, 0, 0), w.Name)
		return
	}
	limit, err := idle.Limit(w, i.Timeout)
	if err != nil {
		log.Warn("invalid "+idle.TimeoutAnnotation+"; the workspace won't sleep", "err", err)
	}
	report, err := i.Probe(ctx, netip.AddrPortFrom(w.PodIP, idle.Port))
	if err != nil {
		i.Metrics.unanswered.Inc()
		log.Debug("no activity report; leaving the workspace running", "err", err)
		return
	}
	recorded := records{
		status: idle.FormatRemoteControlStatus(idle.RemoteControlStatus(w.RemoteControl, report.RemoteControl)),
		inUse:  idle.FormatUses(report.InUse),
	}
	if w.Setup {
		recorded.setup = idle.ParseSetupStatus(report.Setup)
	}
	if w.Outdated {
		recorded.pending = idle.Yes
	}
	i.record(ctx, log, w, recorded)
	step := idle.Next(w, report, limit, i.UpdateAfter)
	i.take(ctx, log.With("idle", time.Duration(report.IdleSeconds)*time.Second, "limit", limit), step, w.Name)
}

func (i *Idler) take(ctx context.Context, log *slog.Logger, step idle.Step, name string) {
	switch step {
	case idle.Sleep:
		err := i.Fleet.Suspend(ctx, name)
		i.Metrics.suspensions.WithLabelValues(result(err, "suspended")).Inc()
		if err != nil {
			log.Error("suspend idle workspace", "err", err)
			return
		}
		log.Info("suspended idle workspace")
	case idle.Restart:
		err := i.Fleet.Restart(ctx, name)
		i.Metrics.restarts.WithLabelValues("suspend", result(err, "ok")).Inc()
		if err != nil {
			log.Error("restart outdated workspace", "err", err)
			return
		}
		log.Info("restarting unused workspace onto its new images")
	case idle.Resume:
		err := i.Fleet.Resume(ctx, name)
		i.Metrics.restarts.WithLabelValues("resume", result(err, "ok")).Inc()
		if err != nil {
			log.Error("resume restarted workspace", "err", err)
			return
		}
		log.Info("resumed workspace on its new images")
	}
}

type records struct {
	status, inUse, setup, pending string
}

func (i *Idler) record(ctx context.Context, log *slog.Logger, w idle.Workspace, r records) {
	changed := map[string]string{}
	if r.status != w.RemoteControlStatus {
		changed[idle.RemoteControlStatusAnnotation] = r.status
	}
	if r.inUse != w.InUse {
		changed[idle.InUseAnnotation] = r.inUse
	}
	if r.setup != w.SetupStatus {
		changed[idle.SetupStatusAnnotation] = r.setup
	}
	if r.pending != w.UpdatePending {
		changed[idle.UpdatePendingAnnotation] = r.pending
	}
	if w.Restarting && w.Running {
		changed[idle.RestartingAnnotation] = ""
	}
	if len(changed) == 0 {
		return
	}
	if err := i.Fleet.Annotate(ctx, w.Name, changed); err != nil {
		log.Error("record Remote Control status, setup status, use and pending update", "err", err)
	}
}

// HTTPProbe reads a workspace's idle.Report. The workspace is untrusted, so the
// answer is bounded in time and size, and redirects and proxies are refused.
func HTTPProbe(timeout time.Duration) Probe {
	client := &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, addr netip.AddrPort) (idle.Report, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr.String()+"/", nil)
		if err != nil {
			return idle.Report{}, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return idle.Report{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return idle.Report{}, fmt.Errorf("activity report from %s: status %d", addr, resp.StatusCode)
		}
		var report idle.Report
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxReport)).Decode(&report); err != nil {
			return idle.Report{}, fmt.Errorf("activity report from %s: %w: %w", addr, ErrReport, err)
		}
		if report.IdleSeconds < 0 || report.IdleSeconds > math.MaxInt64/int64(time.Second) {
			return idle.Report{}, fmt.Errorf("activity report from %s: %w: got %d", addr, ErrReport, report.IdleSeconds)
		}
		return report, nil
	}
}
