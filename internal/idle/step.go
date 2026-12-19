package idle

import "time"

// Step is what the idler does to a workspace in one round.
type Step int

const (
	Stay Step = iota
	// Sleep suspends a workspace idle past its limit.
	Sleep
	// Restart suspends an outdated workspace so it starts again on its pod
	// template's images, and marks it Restarting.
	Restart
	// Resume starts a Restarting workspace whose pod has stopped.
	Resume
)

// Next decides a workspace's Step from its latest report. A running
// workspace sleeps once idle past limit. Otherwise an outdated one restarts
// once nothing has used it for updateAfter; never while in use, and never
// when updateAfter is 0. A workspace the idler restarted resumes once its pod
// has stopped.
func Next(w Workspace, r Report, limit, updateAfter time.Duration) Step {
	if !w.Running {
		if w.Restarting && w.Stopped {
			return Resume
		}
		return Stay
	}
	idleFor := time.Duration(r.IdleSeconds) * time.Second
	switch {
	case limit > 0 && idleFor >= limit:
		return Sleep
	case w.Outdated && updateAfter > 0 && idleFor >= updateAfter && len(r.InUse) == 0:
		return Restart
	}
	return Stay
}
