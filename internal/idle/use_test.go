package idle_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

var (
	base       = idle.Baseline{Init: 1, Reporter: 2, Listener: 7}
	tini       = idle.Process{PID: 1, Start: 1, CPU: 100}
	reporter   = idle.Process{PID: 2, PPID: 1, Start: 2, CPU: 200}
	listener   = idle.Process{PID: 7, PPID: 2, Start: 3, CPU: 200}
	supervisor = idle.Process{PID: 11, PPID: 7, Start: 4, CPU: 500}
	pause      = idle.Process{PID: 90, PPID: 11, Start: 900}
	tmux       = idle.Process{PID: 23, PPID: 1, Start: 5, CPU: 790}
	claude     = idle.Process{PID: 24, PPID: 23, Start: 5, CPU: 2587}
	spawned    = idle.Process{PID: 73, PPID: 24, Start: 60, CPU: 3163}
	rc         = []idle.RemoteControlProcesses{{Supervisor: 11, Harness: 24}}
)

const busy = 10

func ran(p idle.Process, ticks uint64) idle.Process {
	p.CPU += ticks
	return p
}

func sample(ps ...idle.Process) idle.Sample {
	return idle.Sample{Processes: append([]idle.Process{tini, reporter, listener}, ps...), RemoteControl: rc}
}

func TestInUse(t *testing.T) {
	connected := sample(supervisor, pause, tmux, claude, spawned)
	sshShell := []idle.Process{{PID: 100, PPID: 7, Start: 950}, {PID: 101, PPID: 100, Start: 951}, {PID: 102, PPID: 101, Start: 952}}
	tests := []struct {
		name      string
		prev, cur idle.Sample
		want      []idle.Use
	}{
		{"no samples", idle.Sample{}, idle.Sample{}, nil},
		{"the first sample", idle.Sample{}, connected, nil},
		{"a running task in the first sample", idle.Sample{}, idle.Sample{TaskRunning: true}, []idle.Use{idle.UseTask}},
		{"a connected harness nobody drives", connected,
			sample(supervisor, pause, ran(tmux, 1), ran(claude, 1), ran(spawned, 1)), nil},
		{"a harness someone drives", connected,
			sample(supervisor, pause, tmux, ran(claude, 3), ran(spawned, busy-3)), []idle.Use{idle.UseRemoteControl}},
		{"a command the harness runs for its session", connected,
			sample(supervisor, pause, tmux, claude, spawned, idle.Process{PID: 400, PPID: 73, Start: 990, CPU: busy}), []idle.Use{idle.UseRemoteControl}},
		{"a busy tmux server or supervisor", connected,
			sample(ran(supervisor, 50), ran(pause, 50), ran(tmux, 50), claude, spawned), nil},
		{"a harness that restarted runs its start", sample(supervisor, pause, tmux),
			sample(supervisor, pause, tmux, ran(claude, busy)), []idle.Use{idle.UseRemoteControl}},
		{"an SSH session's shell", sample(sshShell...), sample(sshShell...), []idle.Use{idle.UseSSH}},
		{"an SSH session that just opened", connected, sample(append([]idle.Process{supervisor, pause, tmux, claude, spawned}, sshShell...)...), nil},
		{"a nohup job tini adopted", sample(idle.Process{PID: 200, PPID: 1, Start: 960}), sample(idle.Process{PID: 200, PPID: 1, Start: 960}), []idle.Use{idle.UseProcess}},
		{"the user's own shell in the harness's tmux server", sample(tmux, claude, idle.Process{PID: 300, PPID: 23, Start: 970}),
			sample(tmux, claude, idle.Process{PID: 300, PPID: 23, Start: 970}), []idle.Use{idle.UseProcess}},
		{"a tmux server before the supervisor names its harness",
			idle.Sample{Processes: []idle.Process{tmux, claude}}, idle.Sample{Processes: []idle.Process{tmux, claude}}, []idle.Use{idle.UseProcess}},
		{"a reused PID is a new process", sample(idle.Process{PID: 200, PPID: 1, Start: 960}), sample(idle.Process{PID: 200, PPID: 1, Start: 961}), nil},
		{"a zombie", sample(idle.Process{PID: 200, PPID: 1, Start: 960}), sample(idle.Process{PID: 200, PPID: 1, Start: 960, Zombie: true}), nil},
		{"everything at once",
			idle.Sample{Processes: append(connected.Processes, append(sshShell, idle.Process{PID: 200, PPID: 1, Start: 960})...), RemoteControl: rc},
			idle.Sample{Processes: append(sample(supervisor, pause, tmux, ran(claude, busy), spawned).Processes, append(sshShell, idle.Process{PID: 200, PPID: 1, Start: 960})...), RemoteControl: rc, TaskRunning: true},
			idle.Uses},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := idle.InUse(tt.prev, tt.cur, base, busy); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("InUse = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBusyHarnessesNamesOnlyTheHarnessWhoseOwnSessionWorks(t *testing.T) {
	codex := idle.Process{PID: 34, PPID: 23, Start: 6, CPU: 900}
	moved := idle.Process{PID: 44, PPID: 23, Start: 7, CPU: 900}
	sessions := []idle.RemoteControlProcesses{{Name: "claude", Supervisor: 11, Harness: 24}, {Name: "codex", Harness: 34}, {Harness: 44}}
	look := func(ps ...idle.Process) idle.Sample {
		s := sample(append([]idle.Process{supervisor, tmux}, ps...)...)
		s.RemoteControl = sessions
		return s
	}
	connected := look(claude, spawned, codex, moved)
	for _, tt := range []struct {
		name      string
		prev, cur idle.Sample
		want      []string
	}{
		{"the first sample", idle.Sample{}, connected, nil},
		{"two connected harnesses nobody drives", connected, look(ran(claude, 1), spawned, ran(codex, busy-1), moved), nil},
		{"a tool claude runs for its session", connected, look(ran(claude, 3), ran(spawned, busy-3), codex, moved), []string{"claude"}},
		{"codex works while claude waits", connected, look(claude, ran(spawned, 1), ran(codex, busy), moved), []string{"codex"}},
		{"both work", connected, look(ran(claude, busy), spawned, ran(codex, busy), moved), []string{"claude", "codex"}},
		{"only a moved thread works", connected, look(claude, spawned, codex, ran(moved, busy)), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := idle.BusyHarnesses(tt.prev, tt.cur, base, busy); !slices.Equal(got, tt.want) {
				t.Fatalf("BusyHarnesses = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHarnessBusyTicksIsOnePercentOfACPU(t *testing.T) {
	if got := idle.HarnessBusyTicks(10 * time.Second); got != 10 {
		t.Fatalf("HarnessBusyTicks(10s) = %d, want 10 ticks, 100ms", got)
	}
	if got := idle.HarnessBusyTicks(time.Minute); got != 60 {
		t.Fatalf("HarnessBusyTicks(1m) = %d, want 60 ticks", got)
	}
}

func TestInUseAnnotationKeepsOnlyKnownUses(t *testing.T) {
	value := idle.FormatUses([]idle.Use{idle.UseTask, "root", idle.UseSSH})
	if value != "ssh,task" {
		t.Fatalf("FormatUses = %q, want ssh,task", value)
	}
	if got := idle.ParseUses(value); !reflect.DeepEqual(got, []idle.Use{idle.UseSSH, idle.UseTask}) {
		t.Fatalf("ParseUses(%q) = %v", value, got)
	}
	if got := idle.ParseUses("ssh=1,remote-control,,junk"); !reflect.DeepEqual(got, []idle.Use{idle.UseRemoteControl}) {
		t.Fatalf("ParseUses kept %v from a hostile value", got)
	}
	if got := idle.ParseUses(""); got != nil {
		t.Fatalf("ParseUses(\"\") = %v, want none", got)
	}
}
