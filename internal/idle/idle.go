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
	InUseAnnotation               = "hatch.harville.dev/in-use"
	SetupStatusAnnotation         = "hatch.harville.dev/setup-status"
	// UpdatePendingAnnotation is Yes while a workspace's running pod is
	// Outdated.
	UpdatePendingAnnotation = "hatch.harville.dev/update-pending"
	// RestartingAnnotation is Yes from when the idler suspends an outdated
	// workspace to restart it until the workspace runs again.
	RestartingAnnotation = "hatch.harville.dev/restarting"
	Yes                  = "true"
	Never                = "never"
	Port                 = 8222
)

// RemoteControlStates are the states a workspace's Remote Control supervisor
// reports for its harness, in the order it reaches them: installing while it
// installs a missing CLI, install-failed once that failed every try,
// waiting-login, starting, connected, and failed when its session keeps
// ending before it connects.
var RemoteControlStates = []string{"installing", "install-failed", "waiting-login", "starting", "connected", "failed"}

// SetupStates are the states hatch-setup reports while it prepares a
// workspace's repo and setup command: cloning, clone-failed, setting-up,
// setup-failed, and ready once both are done.
var SetupStates = []string{"cloning", "clone-failed", "setting-up", "setup-failed", "ready"}

var ErrStat = errors.New("not a /proc/<pid>/stat line")

// Process is one entry of /proc. PID and Start (clock ticks after boot)
// together name one process, even after its PID is reused. CPU is the clock
// ticks it and its reaped children have run.
type Process struct {
	PID     int
	PPID    int
	Session int
	Start   uint64
	CPU     uint64
	Zombie  bool
}

// Report is what a workspace answers on Port. InUse is what kept it busy in
// its latest sample.
type Report struct {
	IdleSeconds   int64             `json:"idleSeconds"`
	InUse         []Use             `json:"inUse,omitempty"`
	RemoteControl map[string]string `json:"remoteControl,omitempty"`
	Setup         string            `json:"setup,omitempty"`
}

// Workspace is what the idler knows about one workspace Sandbox. PodIP is the
// IP of the running pod the Sandbox controls, and is invalid when there is none.
// RemoteControl lists the harnesses whose Remote Control it runs, and
// RemoteControlStatus is its RemoteControlStatusAnnotation, and InUse its
// InUseAnnotation. Setup is whether it prepares a repo or setup command, and
// SetupStatus is its SetupStatusAnnotation. Outdated is whether its running
// pod runs other images than its pod template names, and UpdatePending its
// UpdatePendingAnnotation. Restarting is whether its RestartingAnnotation is
// Yes, and Stopped whether it is suspended and its pod gone.
type Workspace struct {
	Name                string
	Running             bool
	PodIP               netip.Addr
	Timeout             string
	RemoteControl       []string
	RemoteControlStatus string
	InUse               string
	Setup               bool
	SetupStatus         string
	Outdated            bool
	UpdatePending       string
	Restarting          bool
	Stopped             bool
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
	const state, parent, sessionID, userTime, startTime = 0, 1, 3, 11, 19
	if len(fields) <= startTime {
		return Process{}, ErrStat
	}
	ppid, err := strconv.Atoi(fields[parent])
	if err != nil {
		return Process{}, ErrStat
	}
	session, err := strconv.Atoi(fields[sessionID])
	if err != nil {
		return Process{}, ErrStat
	}
	var cpu uint64
	for _, f := range fields[userTime : userTime+4] {
		ticks, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return Process{}, ErrStat
		}
		cpu += ticks
	}
	start, err := strconv.ParseUint(fields[startTime], 10, 64)
	if err != nil {
		return Process{}, ErrStat
	}
	return Process{PID: pid, PPID: ppid, Session: session, Start: start, CPU: cpu, Zombie: fields[state] == "Z" || fields[state] == "X"}, nil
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
// never suspended for idleness: it isn't running, has no running pod, or its
// TimeoutAnnotation is 0 or never.
func Limit(w Workspace, fallback time.Duration) (time.Duration, error) {
	if !w.Running || !w.PodIP.IsValid() {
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

// ParseSetupStatus keeps a setup state hatch-setup may report, and drops any
// other value. The report comes from inside the workspace.
func ParseSetupStatus(state string) string {
	if slices.Contains(SetupStates, state) {
		return state
	}
	return ""
}
