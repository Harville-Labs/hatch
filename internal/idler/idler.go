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
}

// Probe asks the workspace serving addr how long it has been idle.
type Probe func(ctx context.Context, addr netip.AddrPort) (time.Duration, error)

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

func (i *Idler) check(ctx context.Context, w idle.Workspace) {
	log := i.Log.With("workspace", w.Name)
	limit, err := idle.Limit(w, i.Timeout)
	if err != nil {
		log.Warn("invalid "+idle.TimeoutAnnotation+"; the workspace won't sleep", "err", err)
		return
	}
	if limit == 0 {
		return
	}
	idleFor, err := i.Probe(ctx, netip.AddrPortFrom(w.PodIP, idle.Port))
	if err != nil {
		i.Metrics.unanswered.Inc()
		log.Debug("no activity report; leaving the workspace running", "err", err)
		return
	}
	if idleFor < limit {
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

// HTTPProbe reads a workspace's idle.Report. The workspace is untrusted, so the
// answer is bounded in time and size, and redirects and proxies are refused.
func HTTPProbe(timeout time.Duration) Probe {
	client := &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, addr netip.AddrPort) (time.Duration, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr.String()+"/", nil)
		if err != nil {
			return 0, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("activity report from %s: status %d", addr, resp.StatusCode)
		}
		var report idle.Report
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxReport)).Decode(&report); err != nil {
			return 0, fmt.Errorf("activity report from %s: %w: %w", addr, ErrReport, err)
		}
		if report.IdleSeconds < 0 || report.IdleSeconds > math.MaxInt64/int64(time.Second) {
			return 0, fmt.Errorf("activity report from %s: %w: got %d", addr, ErrReport, report.IdleSeconds)
		}
		return time.Duration(report.IdleSeconds) * time.Second, nil
	}
}
