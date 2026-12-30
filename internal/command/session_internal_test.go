package command

import (
	"errors"
	"maps"
	"syscall"
	"testing"

	"github.com/Harville-Labs/hatch/internal/idle"
)

type sent struct {
	pid    int
	signal syscall.Signal
}

func TestEachProcessGetsEachSignalOnceAndAForkedOneIsReached(t *testing.T) {
	const leader, term, hup, kill = 10, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGKILL
	table := []idle.Process{
		{PID: 10, Session: leader, Start: 1},
		{PID: 11, Session: leader, Start: 2},
		{PID: 12, Session: leader, Start: 2, Zombie: true},
		{PID: 20, Session: 20, Start: 1},
	}
	counts := map[sent]int{}
	s := newSession(leader)
	s.list = func() ([]idle.Process, error) { return table, nil }
	s.kill = func(pid int, sig syscall.Signal) error {
		counts[sent{pid, sig}]++
		return nil
	}
	s.signal(term, hup)
	s.signal(term, hup)
	table = append(table[1:], idle.Process{PID: 13, Session: leader, Start: 3})
	s.signal(term, hup)
	table[0].Start = 4
	s.signal(term)
	s.signal(kill)
	s.signal(kill)
	want := map[sent]int{
		{10, term}: 1, {10, hup}: 1,
		{11, term}: 2, {11, hup}: 1, {11, kill}: 1,
		{13, term}: 1, {13, hup}: 1, {13, kill}: 1,
	}
	if !maps.Equal(counts, want) {
		t.Errorf("signals sent = %v, want %v: once for each process, and again only for a new one under an old PID", counts, want)
	}
}

func TestWithoutAProcessListTheGroupIsSignalledAgainOnlyOnceItsLeaderIsGone(t *testing.T) {
	counts := map[sent]int{}
	gone := false
	s := newSession(10)
	s.list = func() ([]idle.Process, error) { return nil, errors.New("no /proc") }
	s.kill = func(pid int, sig syscall.Signal) error {
		if sig == 0 {
			if gone {
				return syscall.ESRCH
			}
			return nil
		}
		counts[sent{pid, sig}]++
		return nil
	}
	for range 3 {
		s.signal(syscall.SIGTERM)
	}
	gone = true
	for range 3 {
		s.signal(syscall.SIGTERM)
	}
	if want := (map[sent]int{{-10, syscall.SIGTERM}: 2}); !maps.Equal(counts, want) {
		t.Errorf("signals sent = %v, want %v", counts, want)
	}
}
