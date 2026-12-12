package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

// Tracker samples the processes in a workspace and serves how long it has
// been idle. Baseline holds the PIDs that run in every workspace: the init
// process, the reporter and sshd's listener.
type Tracker struct {
	proc     fs.FS
	baseline []int
	now      func() time.Time

	mu         sync.Mutex
	prev       []idle.Process
	lastActive time.Time
}

func New(proc fs.FS, baseline []int, now func() time.Time) *Tracker {
	return &Tracker{proc: proc, baseline: baseline, now: now, lastActive: now()}
}

func (t *Tracker) Sample() error {
	cur, err := Processes(t.proc)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if idle.Busy(t.prev, cur, t.baseline) {
		t.lastActive = t.now()
	}
	t.prev = cur
	return nil
}

func (t *Tracker) Run(ctx context.Context, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := t.Sample(); err != nil {
			log.Error("sample processes", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (t *Tracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "only GET", http.StatusMethodNotAllowed)
		return
	}
	t.mu.Lock()
	report := idle.Report{IdleSeconds: int64(t.now().Sub(t.lastActive) / time.Second)}
	t.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(report)
}

// Processes reads every process in proc, a /proc filesystem. A process that
// exits while it is being read is left out.
func Processes(proc fs.FS) ([]idle.Process, error) {
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var processes []idle.Process
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		stat, err := fs.ReadFile(proc, e.Name()+"/stat")
		if err != nil {
			continue
		}
		p, err := idle.ParseStat(stat)
		if err != nil {
			return nil, fmt.Errorf("process %s: %w", e.Name(), err)
		}
		processes = append(processes, p)
	}
	return processes, nil
}
