package idle

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	TimeoutAnnotation = "hatch.harville.dev/idle-timeout"
	Never             = "never"
	Port              = 8222
)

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
	IdleSeconds int64 `json:"idleSeconds"`
}

// Workspace is what the idler knows about one workspace Sandbox. PodIP is the
// IP of the running pod the Sandbox controls, and is invalid when there is none.
type Workspace struct {
	Name          string
	Running       bool
	PodIP         netip.Addr
	Timeout       string
	RemoteControl bool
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
	if !w.Running || !w.PodIP.IsValid() || w.RemoteControl {
		return 0, nil
	}
	return ParseTimeout(w.Timeout, fallback)
}
