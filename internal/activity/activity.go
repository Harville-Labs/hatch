package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

// Tracker samples a workspace and serves how long it has been idle, what
// kept it in use in the latest sample, and each Remote Control state
// RemoteControl reads. State is the workspace's ~/.local/state/hatch, where
// Remote Control supervisors and agent tasks write theirs.
type Tracker struct {
	proc          fs.FS
	state         fs.FS
	base          idle.Baseline
	harnesses     []string
	busy          uint64
	now           func() time.Time
	RemoteControl func() map[string]string
	Setup         func() string

	mu         sync.Mutex
	prev       idle.Sample
	inUse      []idle.Use
	driven     []string
	lastActive time.Time
}

// New makes a Tracker that samples every interval and runs harnesses'
// Remote Control.
func New(proc, state fs.FS, base idle.Baseline, harnesses []string, interval time.Duration, now func() time.Time) *Tracker {
	return &Tracker{
		proc: proc, state: state, base: base, harnesses: harnesses,
		busy: idle.HarnessBusyTicks(interval), now: now, lastActive: now(),
	}
}

func (t *Tracker) look() (idle.Sample, error) {
	processes, err := Processes(t.proc)
	return idle.Sample{
		Processes:     processes,
		RemoteControl: RemoteControlProcesses(t.state, t.harnesses),
		TaskRunning:   TaskRunning(t.state),
	}, err
}

func (t *Tracker) Sample() error {
	cur, err := t.look()
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.driven = idle.BusyHarnesses(t.prev, cur, t.base, t.busy)
	t.inUse = idle.InUse(t.prev, cur, t.base, t.busy)
	if len(t.inUse) > 0 {
		t.lastActive = t.now()
	}
	t.prev = cur
	return nil
}

// Busy reports whether harness's agent works: it was busy in the latest
// sample, or has run as much CPU since. It does when hatch can't tell.
func (t *Tracker) Busy(harness string) bool {
	now, err := t.look()
	if err != nil {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Contains(t.driven, harness) || slices.Contains(idle.BusyHarnesses(t.prev, now, t.base, t.busy), harness)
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
	report := idle.Report{IdleSeconds: int64(t.now().Sub(t.lastActive) / time.Second), InUse: t.inUse}
	t.mu.Unlock()
	if t.RemoteControl != nil {
		report.RemoteControl = t.RemoteControl()
	}
	if t.Setup != nil {
		report.Setup = t.Setup()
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

func readState(dir fs.FS, name string) (string, bool) {
	f, err := dir.Open(name)
	if err != nil {
		return "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxState))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

// SetupState reads the state hatch-setup writes to setup.state in dir, or ""
// when it has written none.
func SetupState(dir fs.FS) func() string {
	return func() string {
		state, _ := readState(dir, "setup.state")
		return state
	}
}

// RemoteControlStates reads the state each harness's Remote Control
// supervisor writes to remote-control-<harness>.state in dir. A harness
// without a readable file is left out.
func RemoteControlStates(dir fs.FS, harnesses []string) func() map[string]string {
	return func() map[string]string {
		states := map[string]string{}
		for _, h := range harnesses {
			if state, ok := readState(dir, "remote-control-"+h+".state"); ok {
				states[h] = state
			}
		}
		return states
	}
}

// RemoteControlProcesses reads the PIDs each harness's supervisor writes to
// remote-control-<harness>.pids in dir: its own, then its harness command's
// while one runs. The supervisor of a thread that move_session brought writes
// them to moved-<harness>-<session>.pids. A file that doesn't hold one or two
// PIDs is left out.
func RemoteControlProcesses(dir fs.FS, harnesses []string) []idle.RemoteControlProcesses {
	moved, _ := fs.Glob(dir, "moved-*.pids")
	var all []idle.RemoteControlProcesses
	for _, file := range moved {
		if pids, ok := readPIDs(dir, file); ok {
			all = append(all, pids)
		}
	}
	for _, h := range harnesses {
		if pids, ok := readPIDs(dir, "remote-control-"+h+".pids"); ok {
			pids.Name = h
			all = append(all, pids)
		}
	}
	return all
}

func readPIDs(dir fs.FS, file string) (idle.RemoteControlProcesses, bool) {
	value, _ := readState(dir, file)
	fields := strings.Fields(value)
	if len(fields) == 0 || len(fields) > 2 {
		return idle.RemoteControlProcesses{}, false
	}
	var pids [2]int
	for i, f := range fields {
		pid, err := strconv.Atoi(f)
		if err != nil || pid <= 0 {
			return idle.RemoteControlProcesses{}, false
		}
		pids[i] = pid
	}
	return idle.RemoteControlProcesses{Supervisor: pids[0], Harness: pids[1]}, true
}

// TaskRunning reports whether an agent task in dir's tasks directory has
// running or queued in its tasks/<id>/state file: a spawned one is queued while
// its machine gets ready.
func TaskRunning(dir fs.FS) bool {
	tasks, err := fs.ReadDir(dir, "tasks")
	if err != nil {
		return false
	}
	for _, task := range tasks {
		if state, _ := readState(dir, "tasks/"+task.Name()+"/state"); task.IsDir() && (state == "running" || state == "queued") {
			return true
		}
	}
	return false
}
