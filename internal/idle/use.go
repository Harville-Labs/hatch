package idle

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// Use is one reason a workspace counts as in use.
type Use string

const (
	// UseSSH is a process that an SSH session started and that runs in it.
	UseSSH Use = "ssh"
	// UseProcess is any other process left running, such as a nohup job or a
	// shell in a tmux session.
	UseProcess Use = "process"
	// UseRemoteControl is a Remote Control harness that ran at least
	// HarnessBusyTicks of CPU in one sample, as it does while someone drives it.
	UseRemoteControl Use = "remote-control"
	// UseTask is an agent task whose state is running or queued.
	UseTask Use = "task"
)

// Uses lists every Use in the order a report gives them.
var Uses = []Use{UseSSH, UseProcess, UseRemoteControl, UseTask}

// UserHZ is the clock tick of every CPU time in /proc, fixed by Linux's ABI.
const UserHZ = 100

// HarnessBusyTicks is the CPU a Remote Control harness must run in one sample
// interval to count as in use: one percent of a CPU. A connected Claude Code
// with nobody driving it runs about a fifth of that.
func HarnessBusyTicks(interval time.Duration) uint64 {
	return uint64(interval * UserHZ / time.Second / 100)
}

// RemoteControlProcesses are the PIDs one Remote Control supervisor reports:
// its own and the harness command's in its tmux session, 0 when none runs.
// Name is the harness, or "" for a thread that move_session brought, which
// has a session of its own.
type RemoteControlProcesses struct {
	Name       string
	Supervisor int
	Harness    int
}

// Baseline names the processes every workspace runs: Init and Reporter never
// count, and SSH sessions are the children of Listener, sshd's listener.
type Baseline struct {
	Init, Reporter, Listener int
}

// Sample is one look at a workspace.
type Sample struct {
	Processes     []Process
	RemoteControl []RemoteControlProcesses
	TaskRunning   bool
}

type role int

const (
	other role = iota
	session
	ignored
	harness
)

type identity struct {
	pid   int
	start uint64
}

func (s Sample) byIdentity() map[identity]Process {
	all := make(map[identity]Process, len(s.Processes))
	for _, p := range s.Processes {
		all[identity{p.PID, p.Start}] = p
	}
	return all
}

type root struct {
	role    role
	harness string
}

func ticks(before map[identity]Process, p Process) uint64 {
	earlier := before[identity{p.PID, p.Start}]
	if p.CPU <= earlier.CPU {
		return 0
	}
	return p.CPU - earlier.CPU
}

// BusyHarnesses names the harnesses whose own Remote Control session ran at
// least harnessBusy ticks of CPU between prev and cur, counted as InUse
// counts them all together. A thread that move_session brought never counts.
func BusyHarnesses(prev, cur Sample, base Baseline, harnessBusy uint64) []string {
	if len(prev.Processes) == 0 {
		return nil
	}
	before, roots := prev.byIdentity(), classify(cur, base)
	cpu := map[string]uint64{}
	for _, p := range cur.Processes {
		if r := roots[p.PID]; r.role == harness && r.harness != "" {
			cpu[r.harness] += ticks(before, p)
		}
	}
	maps.DeleteFunc(cpu, func(_ string, ran uint64) bool { return ran == 0 || ran < harnessBusy })
	return slices.Sorted(maps.Keys(cpu))
}

// InUse reports what kept a workspace busy between prev and cur, in Uses
// order. A process counts once it is alive in both samples, so one shorter
// than an interval, such as a readiness probe's connection, never does.
// Remote Control supervisors and the tmux server that hosts a harness never
// count, and a harness counts only by the CPU it and its children ran, since
// a connected harness runs forever whether or not anyone drives it.
func InUse(prev, cur Sample, base Baseline, harnessBusy uint64) []Use {
	if len(prev.Processes) == 0 {
		if cur.TaskRunning {
			return []Use{UseTask}
		}
		return nil
	}
	before, roots := prev.byIdentity(), classify(cur, base)
	used := map[Use]bool{UseTask: cur.TaskRunning}
	var harnessCPU uint64
	for _, p := range cur.Processes {
		earlier, seen := before[identity{p.PID, p.Start}]
		switch roots[p.PID].role {
		case harness:
			harnessCPU += ticks(before, p)
		case session:
			used[UseSSH] = used[UseSSH] || seen && !p.Zombie && !earlier.Zombie
		case other:
			used[UseProcess] = used[UseProcess] || seen && !p.Zombie && !earlier.Zombie
		}
	}
	used[UseRemoteControl] = harnessCPU > 0 && harnessCPU >= harnessBusy
	var uses []Use
	for _, u := range Uses {
		if used[u] {
			uses = append(uses, u)
		}
	}
	return uses
}

func classify(s Sample, base Baseline) map[int]root {
	parent := make(map[int]int, len(s.Processes))
	for _, p := range s.Processes {
		parent[p.PID] = p.PPID
	}
	roots := map[int]root{base.Listener: {role: session}}
	for _, rc := range s.RemoteControl {
		if rc.Supervisor > 0 {
			roots[rc.Supervisor] = root{role: ignored}
		}
		if rc.Harness > 0 {
			roots[rc.Harness] = root{role: harness, harness: rc.Name}
		}
	}
	under := make(map[int]root, len(s.Processes))
	for _, p := range s.Processes {
		under[p.PID] = root{role: other}
		for pid, steps := p.PID, 0; pid > 0 && steps <= len(s.Processes); pid, steps = parent[pid], steps+1 {
			if r, ok := roots[pid]; ok {
				under[p.PID] = r
				break
			}
		}
	}
	for _, rc := range s.RemoteControl {
		if host, ok := parent[rc.Harness]; ok && rc.Harness > 0 {
			under[host] = root{role: ignored}
		}
	}
	for _, pid := range []int{base.Init, base.Reporter, base.Listener} {
		under[pid] = root{role: ignored}
	}
	return under
}

// FormatUses writes the known uses in value as InUseAnnotation's value, such
// as ssh,remote-control. The uses come from inside the workspace.
func FormatUses(value []Use) string {
	var parts []string
	for _, u := range KnownUses(value) {
		parts = append(parts, string(u))
	}
	return strings.Join(parts, ",")
}

// ParseUses reads InUseAnnotation's value, keeping only known uses.
func ParseUses(value string) []Use {
	var uses []Use
	for part := range strings.SplitSeq(value, ",") {
		uses = append(uses, Use(part))
	}
	return KnownUses(uses)
}

// KnownUses keeps the uses in value that Uses lists, in its order.
func KnownUses(value []Use) []Use {
	var known []Use
	for _, u := range Uses {
		if slices.Contains(value, u) {
			known = append(known, u)
		}
	}
	return known
}
