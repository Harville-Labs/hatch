package command

type phase int

const (
	starting phase = iota
	running
	stopping
	lingering
	clearing
	gone
)

type event int

const (
	launched event = iota
	stopAsked
	commandEnded
	processesEnded
)

var transitions = map[phase]map[event]phase{
	starting:  {launched: running},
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
