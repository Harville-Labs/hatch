package command

import (
	"os"
	"syscall"

	"github.com/Harville-Labs/hatch/internal/activity"
)

// session is every process of the session leader started, whatever process
// groups they made.
type session struct{ leader int }

func (s session) others() ([]int, error) {
	all, err := activity.Processes(os.DirFS("/proc"))
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, p := range all {
		if p.Session == s.leader && !p.Zombie {
			pids = append(pids, p.PID)
		}
	}
	return pids, nil
}

func (s session) alive() bool {
	pids, err := s.others()
	if err != nil {
		return syscall.Kill(-s.leader, 0) == nil
	}
	return len(pids) > 0
}

func (s session) signal(signals ...syscall.Signal) {
	pids, _ := s.others()
	for _, sig := range signals {
		_ = syscall.Kill(-s.leader, sig)
		for _, pid := range pids {
			_ = syscall.Kill(pid, sig)
		}
	}
}
