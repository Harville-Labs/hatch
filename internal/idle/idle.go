package idle

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	TimeoutAnnotation             = "hatch.harville.dev/idle-timeout"
	RemoteControlStatusAnnotation = "hatch.harville.dev/remote-control-status"
	Never                         = "never"
	Port                          = 8222
)

// RemoteControlStates are the states a workspace's Remote Control supervisor
// reports for its harness, in the order it reaches them: installing while it
// installs a missing CLI, install-failed once that failed every try,
// waiting-login, starting, connected, and failed when its session keeps
// ending before it connects.
var RemoteControlStates = []string{"installing", "install-failed", "waiting-login", "starting", "connected", "failed"}

var ErrStat = errors.New("not a /proc/<pid>/stat line")

// Process is one entry of /proc. PID and Start (clock ticks after boot)
// together name one process, even after its PID is reused.
type Process struct {
	PID    int
	Start  uint64
	Zombie bool
}

// Report is what a workspace answers on Port.
type Report struct {
	IdleSeconds   int64             `json:"idleSeconds"`
	RemoteControl map[string]string `json:"remoteControl,omitempty"`
}

// Workspace is what the idler knows about one workspace Sandbox. PodIP is the
// IP of the running pod the Sandbox controls, and is invalid when there is none.
// RemoteControl lists the harnesses whose Remote Control it runs, and
// RemoteControlStatus is its RemoteControlStatusAnnotation.
type Workspace struct {
	Name                string
	Running             bool
	PodIP               netip.Addr
	Timeout             string
	RemoteControl       []string
	RemoteControlStatus string
}

func ParseStat(stat []byte) (Process, error) {
	line := string(stat)
	open := strings.IndexByte(line, '(')
	end := strings.LastIndexByte(line, ')')
	if open < 0 || end < open {
		return Process{}, ErrStat
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line[:open]))
	if err != nil {
		return Process{}, ErrStat
	}
	fields := strings.Fields(line[end+1:])
	const state, startTime = 0, 19
	if len(fields) <= startTime {
		return Process{}, ErrStat
	}
	start, err := strconv.ParseUint(fields[startTime], 10, 64)
	if err != nil {
		return Process{}, ErrStat
	}
	return Process{PID: pid, Start: start, Zombie: fields[state] == "Z" || fields[state] == "X"}, nil
}

// Busy reports whether a live process outside baseline appears in both
// samples. A process that lives less than one sampling interval, such as the
// sshd child a TCP readiness probe starts, never counts.
func Busy(prev, cur []Process, baseline []int) bool {
	type id struct {
		pid   int
		start uint64
	}
	before := make(map[id]bool, len(prev))
	for _, p := range prev {
		if !p.Zombie {
			before[id{p.PID, p.Start}] = true
		}
	}
	for _, p := range cur {
		if p.Zombie || slices.Contains(baseline, p.PID) {
			continue
		}
		if before[id{p.PID, p.Start}] {
			return true
		}
	}
	return false
}

// ParseTimeout reads an idle timeout. Empty means fallback; 0 and never mean
// the workspace never sleeps for idleness, returned as 0.
func ParseTimeout(value string, fallback time.Duration) (time.Duration, error) {
	if value == "" {
		return fallback, nil
	}
	if value == Never {
		return 0, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("idle timeout %q must be a duration such as 30m or 2h, or 0 or %s to never sleep", value, Never)
	}
	return d, nil
}

// Limit is how long w may stay idle before it is suspended. It is 0 when w is
// never suspended for idleness: it isn't running, has no running pod, runs
// Remote Control, or its TimeoutAnnotation is 0 or never.
func Limit(w Workspace, fallback time.Duration) (time.Duration, error) {
	if !w.Running || !w.PodIP.IsValid() || len(w.RemoteControl) > 0 {
		return 0, nil
	}
	return ParseTimeout(w.Timeout, fallback)
}

// RemoteControlStatus keeps the states a report gives for harnesses, the
// workspace's own list, and drops any other harness and any state outside
// RemoteControlStates. The report comes from inside the workspace.
func RemoteControlStatus(harnesses []string, report map[string]string) map[string]string {
	status := map[string]string{}
	for _, h := range harnesses {
		if state, ok := report[h]; ok && slices.Contains(RemoteControlStates, state) {
			status[h] = state
		}
	}
	return status
}

// FormatRemoteControlStatus writes status as RemoteControlStatusAnnotation's
// value, such as claude=connected,codex=starting, sorted by harness.
func FormatRemoteControlStatus(status map[string]string) string {
	parts := make([]string, 0, len(status))
	for _, h := range slices.Sorted(maps.Keys(status)) {
		parts = append(parts, h+"="+status[h])
	}
	return strings.Join(parts, ",")
}

// ParseRemoteControlStatus reads RemoteControlStatusAnnotation's value,
// keeping only harnesses' entries with a known state.
func ParseRemoteControlStatus(harnesses []string, value string) map[string]string {
	report := map[string]string{}
	for part := range strings.SplitSeq(value, ",") {
		if h, state, ok := strings.Cut(part, "="); ok {
			report[h] = state
		}
	}
	return RemoteControlStatus(harnesses, report)
}
