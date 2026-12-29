package command

import (
	"os"
	"syscall"

	"github.com/Harville-Labs/hatch/internal/activity"
	"github.com/Harville-Labs/hatch/internal/idle"
)

type session struct {
	leader int
	list   func() ([]idle.Process, error)
	kill   func(pid int, sig syscall.Signal) error
	told   map[notice]bool
}

type notice struct {
	pid    int
	start  uint64
	signal syscall.Signal
}

func newSession(leader int) *session {
	list := func() ([]idle.Process, error) { return activity.Processes(os.DirFS("/proc")) }
	return &session{leader: leader, list: list, kill: syscall.Kill, told: map[notice]bool{}}
}

func members(all []idle.Process, leader int) []idle.Process {
	var in []idle.Process
	for _, p := range all {
		if p.Session == leader && !p.Zombie {
			in = append(in, p)
		}
	}
	return in
}

func untold(processes []idle.Process, signals []syscall.Signal, told map[notice]bool) []notice {
	var due []notice
	for _, sig := range signals {
		for _, p := range processes {
			if n := (notice{p.PID, p.Start, sig}); !told[n] {
				due = append(due, n)
			}
		}
	}
	return due
}

func (s *session) alive() bool {
	all, err := s.list()
	if err != nil {
		return s.kill(-s.leader, 0) == nil
	}
	return len(members(all, s.leader)) > 0
}

func (s *session) signal(signals ...syscall.Signal) {
	all, err := s.list()
	if err != nil {
		s.signalGroup(signals)
		return
	}
	for _, n := range untold(members(all, s.leader), signals, s.told) {
		s.told[n] = true
		_ = s.kill(n.pid, n.signal)
	}
}

func (s *session) signalGroup(signals []syscall.Signal) {
	group := idle.Process{PID: -s.leader}
	if leaderGone := s.kill(s.leader, 0) != nil; leaderGone {
		group.Start = 1
	}
	for _, n := range untold([]idle.Process{group}, signals, s.told) {
		s.told[n] = n.signal != syscall.SIGKILL
		_ = s.kill(n.pid, n.signal)
	}
}
