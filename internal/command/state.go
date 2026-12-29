package command

type phase int

const (
	running phase = iota
	stopping
	lingering
	clearing
	gone
)

type event int

const (
	stopAsked event = iota
	commandEnded
	processesEnded
)

// transitions says how a command moves on. A command that ended may leave
// processes behind: it lingers until they end, and clears once told to stop.
var transitions = map[phase]map[event]phase{
	running:   {stopAsked: stopping, commandEnded: lingering},
	stopping:  {commandEnded: clearing},
	lingering: {stopAsked: clearing, processesEnded: gone},
	clearing:  {processesEnded: gone},
}

func (p phase) next(e event) (phase, bool) {
	to, ok := transitions[p][e]
	return to, ok
}

func (p phase) commandRuns() bool { return p == running || p == stopping }
