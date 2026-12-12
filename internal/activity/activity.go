package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

// Tracker samples the processes in a workspace and serves how long it has
// been idle, and each Remote Control state RemoteControl reads. Baseline holds
// the PIDs that run in every workspace: the init process, the reporter and
// sshd's listener.
type Tracker struct {
	proc          fs.FS
	baseline      []int
	now           func() time.Time
	RemoteControl func() map[string]string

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
	if t.RemoteControl != nil {
		report.RemoteControl = t.RemoteControl()
	}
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

const maxState = 64

// RemoteControlStates reads the state each harness's Remote Control
// supervisor writes to remote-control-<harness>.state in dir. A harness
// without a readable file is left out.
func RemoteControlStates(dir fs.FS, harnesses []string) func() map[string]string {
	return func() map[string]string {
		states := map[string]string{}
		for _, h := range harnesses {
			f, err := dir.Open("remote-control-" + h + ".state")
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, maxState))
			_ = f.Close()
			if err == nil {
				states[h] = strings.TrimSpace(string(data))
			}
		}
		return states
	}
}
