package idle_test

import (
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/idle"
)

func TestNext(t *testing.T) {
	const limit, after = time.Hour, 15 * time.Minute
	idleFor := func(d time.Duration, uses ...idle.Use) idle.Report {
		return idle.Report{IdleSeconds: int64(d / time.Second), InUse: uses}
	}
	current := idle.Workspace{Running: true}
	outdated := idle.Workspace{Running: true, Outdated: true}
	tests := []struct {
		name         string
		w            idle.Workspace
		r            idle.Report
		limit, after time.Duration
		want         idle.Step
	}{
		{"busy", current, idleFor(0, idle.UseSSH), limit, after, idle.Stay},
		{"idle past its limit sleeps", current, idleFor(limit), limit, after, idle.Sleep},
		{"never sleeps without a limit", current, idleFor(99 * time.Hour), 0, after, idle.Stay},
		{"outdated and unused restarts", outdated, idleFor(after), 0, after, idle.Restart},
		{"outdated and unused for less stays", outdated, idleFor(after - time.Second), 0, after, idle.Stay},
		{"outdated but in use stays", outdated, idleFor(time.Hour, idle.UseProcess), 0, after, idle.Stay},
		{"outdated with updates off stays", outdated, idleFor(time.Hour), 0, 0, idle.Stay},
		{"outdated and idle past its limit sleeps", outdated, idleFor(limit), limit, after, idle.Sleep},
		{"restarting and stopped resumes", idle.Workspace{Restarting: true, Stopped: true}, idle.Report{}, limit, after, idle.Resume},
		{"restarting and still stopping stays", idle.Workspace{Restarting: true}, idle.Report{}, limit, after, idle.Stay},
		{"asleep stays asleep", idle.Workspace{Stopped: true}, idle.Report{}, limit, after, idle.Stay},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := idle.Next(tt.w, tt.r, tt.limit, tt.after); got != tt.want {
				t.Fatalf("Next = %d, want %d", got, tt.want)
			}
		})
	}
}
