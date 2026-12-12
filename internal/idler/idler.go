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
	// SetRemoteControlStatus sets the workspace's idle.RemoteControlStatusAnnotation, or removes it when status is empty.
	SetRemoteControlStatus(ctx context.Context, name, status string) error
}

// Probe reads the activity report of the workspace serving addr.
type Probe func(ctx context.Context, addr netip.AddrPort) (idle.Report, error)

type Idler struct {
	Fleet   Fleet
	Probe   Probe
	Timeout time.Duration
	Log     *slog.Logger
	Metrics *Metrics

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

// check reads a workspace's report when it may sleep or runs Remote Control.
// A Remote Control workspace is never suspended, but its report's status is
// recorded; a workspace that isn't running loses any status it had.
func (i *Idler) check(ctx context.Context, w idle.Workspace) {
	log := i.Log.With("workspace", w.Name)
	limit, err := idle.Limit(w, i.Timeout)
	if err != nil {
		log.Warn("invalid "+idle.TimeoutAnnotation+"; the workspace won't sleep", "err", err)
		return
	}
	watch := len(w.RemoteControl) > 0 && w.Running && w.PodIP.IsValid()
	if !watch {
		i.recordStatus(ctx, log, w, "")
	}
	if limit == 0 && !watch {
		return
	}
	report, err := i.Probe(ctx, netip.AddrPortFrom(w.PodIP, idle.Port))
	if err != nil {
		i.Metrics.unanswered.Inc()
		log.Debug("no activity report; leaving the workspace running", "err", err)
		return
	}
	if watch {
		i.recordStatus(ctx, log, w, idle.FormatRemoteControlStatus(idle.RemoteControlStatus(w.RemoteControl, report.RemoteControl)))
	}
	idleFor := time.Duration(report.IdleSeconds) * time.Second
	if limit == 0 || idleFor < limit {
		return
	}
	err = i.Fleet.Suspend(ctx, w.Name)
	i.Metrics.suspensions.WithLabelValues(result(err, "suspended")).Inc()
	if err != nil {
		log.Error("suspend idle workspace", "err", err)
		return
	}
	log.Info("suspended idle workspace", "idle", idleFor, "limit", limit)
}

func (i *Idler) recordStatus(ctx context.Context, log *slog.Logger, w idle.Workspace, status string) {
	if status == w.RemoteControlStatus {
		return
	}
	if err := i.Fleet.SetRemoteControlStatus(ctx, w.Name, status); err != nil {
		log.Error("record Remote Control status", "err", err)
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
