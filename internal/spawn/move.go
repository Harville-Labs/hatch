package spawn

import (
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A Mover is how the running session of one harness gets to a workspace. It is
// a Thread, which hatch carries there.
type Mover interface {
	Harness() string
	// Command is the shell command that carries out to on the computer the
	// session runs on, or "" when hatch has nothing to send. It works in any
	// POSIX shell, and with macOS's bash and tools.
	Command(to Move) string
	// Next tells the session what to do once workspace is ready.
	Next(workspace string) string
}

// A Thread is a harness whose conversation hatch carries. Its export script
// runs on the computer the session is on: export_thread sets session to the
// running session's id and saves its conversation in the directory it is given,
// and where_to_open says where the moved session is. link starts every link it
// may answer, or is "" when the harness has none. The workspace image's threads
// directory imports and resumes it.
type Thread struct {
	harness string
	export  string
	link    string
}

var (
	//go:embed move.sh
	move string
	//go:embed threads/claude.sh
	claudeThread string
	//go:embed threads/codex.sh
	codexThread string
	//go:embed threads/opencode.sh
	openCodeThread string
	//go:embed threads/antigravity.sh
	antigravityThread string
	//go:embed threads/grok.sh
	grokThread string
	//go:embed threads/pi.sh
	piThread string

	movers = []Mover{
		Thread{harness: "claude", export: claudeThread, link: "https://claude.ai/code/"},
		Thread{harness: "codex", export: codexThread},
		Thread{harness: "opencode", export: openCodeThread},
		Thread{harness: "antigravity", export: antigravityThread, link: "https://antigravity.google.com/"},
		Thread{harness: "grok", export: grokThread},
		Thread{harness: "pi", export: piThread},
	}

	ErrNoMover = errors.New("hatch can't move a conversation of that harness")
)

const (
	threadNext = "make this your last step: run command in your shell with a timeout of 10 minutes, exactly as it is, and give the owner what it prints about where to open the session. " +
		"Then stop working on this thread here: from that moment both copies would go their own way. " +
		"If command fails, do what it says and run the same command again; it never starts a second copy, and another move_session call without workspace would make another workspace"
)

// MoverNamed finds the Mover of a harness.
func MoverNamed(harness string) (Mover, error) {
	i := slices.IndexFunc(movers, func(m Mover) bool { return m.Harness() == harness })
	if i < 0 {
		return nil, fmt.Errorf("%q: %w; harness must be one of: %s", harness, ErrNoMover, strings.Join(MoverNames(), ", "))
	}
	return movers[i], nil
}

// MoverNames lists the harnesses whose sessions can move.
func MoverNames() []string {
	names := make([]string, len(movers))
	for i, m := range movers {
		names[i] = m.Harness()
	}
	return names
}

// Move is where a running session goes: through the gateway at Host and Port,
// which proves itself with HostKey, to Workspace. Directory is the one it works
// in on the computer it leaves.
type Move struct {
	Workspace string
	Host      string
	Port      int
	HostKey   string
	Directory string
}

func (t Thread) Harness() string        { return t.harness }
func (t Thread) Command(to Move) string { return to.command(t.harness, t.export, t.link) }
func (t Thread) Next(string) string     { return threadNext }

const moveEnd = "HATCH_MOVE"

func (to Move) command(harness, export, link string) string {
	args := quote([]string{harness, to.Workspace, to.Host, strconv.Itoa(to.Port), to.HostKey, to.Directory, link})
	script := strings.TrimPrefix(common, "#!/bin/bash\n") + work + export + move
	return "bash -s -- " + args + " <<'" + moveEnd + "'\n{\n" + script + "exit 0\n} </dev/null\n" + moveEnd + "\n"
}
