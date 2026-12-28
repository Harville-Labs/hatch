package spawn

import (
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A Mover is a harness whose running session can move to a workspace. Its
// export script runs on the computer the session is on. It defines
// export_thread, which sets session to the running session's id and writes its
// conversation to the file it is given. The workspace image's hatch-move and
// hatch-remote-control import and resume it.
type Mover struct {
	Harness string
	export  string
}

var (
	//go:embed move.sh
	move string
	//go:embed threads/claude.sh
	claudeThread string

	movers = []Mover{
		{Harness: "claude", export: claudeThread},
	}

	ErrNoMover = errors.New("hatch can't move a conversation of that harness")
)

// MoverNamed finds the Mover of a harness.
func MoverNamed(harness string) (Mover, error) {
	i := slices.IndexFunc(movers, func(m Mover) bool { return m.Harness == harness })
	if i < 0 {
		return Mover{}, fmt.Errorf("%q: %w; harness must be one of: %s", harness, ErrNoMover, strings.Join(MoverNames(), ", "))
	}
	return movers[i], nil
}

// MoverNames lists the harnesses whose sessions can move.
func MoverNames() []string {
	names := make([]string, len(movers))
	for i, m := range movers {
		names[i] = m.Harness
	}
	return names
}

// Move is where a running session goes: through the gateway at Host and Port,
// which proves itself with HostKey, to Workspace. Directory is the one it works
// in on the computer it leaves. Link starts every link its harness answers.
type Move struct {
	Workspace string
	Host      string
	Port      int
	HostKey   string
	Directory string
	Link      string
}

const moveEnd = "HATCH_MOVE"

// Command is the shell command that carries out to on the computer m's session
// runs on. It works in any POSIX shell, and with macOS's bash and tools.
func (m Mover) Command(to Move) string {
	args := quote([]string{m.Harness, to.Workspace, to.Host, strconv.Itoa(to.Port), to.HostKey, to.Directory, to.Link})
	script := strings.TrimPrefix(common, "#!/bin/bash\n") + work + m.export + move
	return "bash -s -- " + args + " <<'" + moveEnd + "'\n{\n" + script + "exit 0\n} </dev/null\n" + moveEnd + "\n"
}
