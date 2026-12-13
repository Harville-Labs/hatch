package idle_test

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

func TestBusy(t *testing.T) {
	const reporter, sshd = 7, 8
	baseline := []int{1, reporter, sshd}
	tini := idle.Process{PID: 1, Start: 10}
	self := idle.Process{PID: reporter, Start: 11}
	listener := idle.Process{PID: sshd, Start: 12}
	agent := idle.Process{PID: 40, Start: 500}
	tests := []struct {
		name      string
		prev, cur []idle.Process
		want      bool
	}{
		{"no samples", nil, nil, false},
		{"first sample has a process", nil, []idle.Process{tini, self, listener, agent}, false},
		{"only the baseline in both samples", []idle.Process{tini, self, listener}, []idle.Process{tini, self, listener}, false},
		{"a process alive in both samples", []idle.Process{tini, self, listener, agent}, []idle.Process{tini, self, listener, agent}, true},
		{"a process that started since the last sample", []idle.Process{tini, self, listener}, []idle.Process{tini, self, listener, agent}, false},
		{"a process that ended since the last sample", []idle.Process{tini, self, listener, agent}, []idle.Process{tini, self, listener}, false},
		{"a reused PID is a new process", []idle.Process{agent}, []idle.Process{{PID: agent.PID, Start: agent.Start + 1}}, false},
		{"a process that became a zombie", []idle.Process{agent}, []idle.Process{{PID: agent.PID, Start: agent.Start, Zombie: true}}, false},
		{"a zombie in both samples", []idle.Process{{PID: 41, Start: 9, Zombie: true}}, []idle.Process{{PID: 41, Start: 9, Zombie: true}}, false},
		{"a baseline PID always alive", []idle.Process{listener}, []idle.Process{listener}, false},
		{"one busy process among new ones", []idle.Process{agent}, []idle.Process{{PID: 99, Start: 1}, agent, {PID: 100, Start: 2}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := idle.Busy(tt.prev, tt.cur, baseline); got != tt.want {
				t.Fatalf("Busy = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseStat(t *testing.T) {
	tail := " 1 1 1 0 -1 4194560 100 0 0 0 0 0 0 0 20 0 1 0 %s 1000 100"
	line := func(head, start string) []byte {
		return []byte(head + fmt.Sprintf(tail, start))
	}
	tests := []struct {
		name    string
		stat    []byte
		want    idle.Process
		wantErr bool
	}{
		{"sleeping process", line("42 (sleep) S", "12345"), idle.Process{PID: 42, Start: 12345}, false},
		{"running process", line("7 (node) R", "9"), idle.Process{PID: 7, Start: 9}, false},
		{"zombie", line("8 (sh) Z", "10"), idle.Process{PID: 8, Start: 10, Zombie: true}, false},
		{"dead", line("8 (sh) X", "10"), idle.Process{PID: 8, Start: 10, Zombie: true}, false},
		{"command with spaces and parentheses", line("9 (a (b) c) S", "11"), idle.Process{PID: 9, Start: 11}, false},
		{"trailing newline", append(line("5 (x) S", "3"), '\n'), idle.Process{PID: 5, Start: 3}, false},
		{"empty", nil, idle.Process{}, true},
		{"no command", []byte("42 S 1 1"), idle.Process{}, true},
		{"PID not a number", line("x (sleep) S", "1"), idle.Process{}, true},
		{"too few fields", []byte("42 (sleep) S 1 1 1"), idle.Process{}, true},
		{"start time not a number", line("42 (sleep) S", "soon"), idle.Process{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := idle.ParseStat(tt.stat)
			if tt.wantErr {
				if !errors.Is(err, idle.ErrStat) {
					t.Fatalf("ParseStat error = %v, want ErrStat", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ParseStat = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestParseTimeout(t *testing.T) {
	const fallback = 30 * time.Minute
	tests := []struct {
		value   string
		want    time.Duration
		wantErr bool
	}{
		{"", fallback, false},
		{"0", 0, false},
		{"0s", 0, false},
		{"never", 0, false},
		{"20s", 20 * time.Second, false},
		{"1h30m", 90 * time.Minute, false},
		{"-5m", 0, true},
		{"Never", 0, true},
		{"30", 0, true},
		{" 30m", 0, true},
		{"soon", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			got, err := idle.ParseTimeout(tt.value, fallback)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("ParseTimeout(%q) = %v, %v; want %v, error %v", tt.value, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestLimit(t *testing.T) {
	const fallback = 30 * time.Minute
	ip := netip.MustParseAddr("10.0.0.7")
	tests := []struct {
		name    string
		w       idle.Workspace
		want    time.Duration
		wantErr bool
	}{
		{"running with the default", idle.Workspace{Running: true, PodIP: ip}, fallback, false},
		{"running with its own timeout", idle.Workspace{Running: true, PodIP: ip, Timeout: "2h"}, 2 * time.Hour, false},
		{"opted out with never", idle.Workspace{Running: true, PodIP: ip, Timeout: "never"}, 0, false},
		{"opted out with 0", idle.Workspace{Running: true, PodIP: ip, Timeout: "0"}, 0, false},
		{"running Remote Control", idle.Workspace{Running: true, PodIP: ip, RemoteControl: []string{"claude"}}, 0, false},
		{"running Remote Control with its own timeout", idle.Workspace{Running: true, PodIP: ip, Timeout: "2h", RemoteControl: []string{"claude"}}, 0, false},
		{"suspended", idle.Workspace{PodIP: ip}, 0, false},
		{"running without a pod", idle.Workspace{Running: true}, 0, false},
		{"suspended with a bad timeout", idle.Workspace{Timeout: "soon"}, 0, false},
		{"running with a bad timeout", idle.Workspace{Running: true, PodIP: ip, Timeout: "soon"}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := idle.Limit(tt.w, fallback)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("Limit = %v, %v; want %v, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestRemoteControlStatusKeepsOnlyTheWorkspacesHarnessesInKnownStates(t *testing.T) {
	tests := []struct {
		name      string
		harnesses []string
		report    map[string]string
		want      map[string]string
	}{
		{"every known state", []string{"claude", "codex"}, map[string]string{"claude": "connected", "codex": "waiting-login"},
			map[string]string{"claude": "connected", "codex": "waiting-login"}},
		{"installing and a failed install", []string{"claude", "t3"}, map[string]string{"claude": "installing", "t3": "install-failed"},
			map[string]string{"claude": "installing", "t3": "install-failed"}},
		{"the state an older image reported before it installed CLIs", []string{"claude"}, map[string]string{"claude": "waiting-install"}, map[string]string{}},
		{"a harness the workspace doesn't run", []string{"claude"}, map[string]string{"claude": "starting", "codex": "connected"},
			map[string]string{"claude": "starting"}},
		{"a state outside the table", []string{"claude"}, map[string]string{"claude": "connected=yes,codex=connected"}, map[string]string{}},
		{"no report", []string{"claude"}, nil, map[string]string{}},
		{"no harnesses", nil, map[string]string{"claude": "connected"}, map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := idle.RemoteControlStatus(tt.harnesses, tt.report); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("RemoteControlStatus = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRemoteControlStatusAnnotationRoundTrips(t *testing.T) {
	status := map[string]string{"codex": "starting", "claude": "connected"}
	value := idle.FormatRemoteControlStatus(status)
	if value != "claude=connected,codex=starting" {
		t.Fatalf("FormatRemoteControlStatus = %q", value)
	}
	if got := idle.ParseRemoteControlStatus([]string{"claude", "codex"}, value); !reflect.DeepEqual(got, status) {
		t.Fatalf("ParseRemoteControlStatus = %v, want %v", got, status)
	}
	if got := idle.ParseRemoteControlStatus([]string{"claude"}, "claude=root,codex=connected,junk"); len(got) != 0 {
		t.Fatalf("ParseRemoteControlStatus kept %v from a hostile value", got)
	}
}
