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
// a Thread, which hatch carries there, or an App, which moves its own threads.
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
// running session's id and prompts to how many messages its owner wrote, or 0 when
// it can't tell, and saves its conversation in the directory it is given,
// and where_to_open says where the moved session is. link starts every link it
// may answer, or is "" when the harness has none. The workspace image's threads
// directory imports and resumes it.
type Thread struct {
	harness string
	export  string
	link    string
}

// An App moves its own threads. files is the script that lets hatch send the
// repository the app leaves behind, or "" when the app carries the work too.
type App struct {
	harness string
	files   string
	next    string
}

var (
	//go:embed move.sh
	move string
	//go:embed stays.sh
	stays string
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
	//go:embed threads/scuttle.sh
	scuttleFiles string

	movers = []Mover{
		Thread{harness: "claude", export: claudeThread, link: "https://claude.ai/code/"},
		Thread{harness: "codex", export: codexThread},
		Thread{harness: "opencode", export: openCodeThread},
		Thread{harness: "antigravity", export: antigravityThread, link: "https://antigravity.google.com/"},
		Thread{harness: "grok", export: grokThread},
		Thread{harness: "pi", export: piThread},
		App{harness: "scuttle", files: scuttleFiles, next: scuttleNext},
		App{harness: "t3", next: t3Next},
	}

	ErrNoMover = errors.New("hatch can't move a conversation of that harness")
)

const (
	threadNext = "make this your last step: run command in your shell with a timeout of 10 minutes, exactly as it is, and give the owner what it prints about where to open the session and about anything that wasn't moved or sent. " +
		"Then stop working on this thread here: from that moment both copies would go their own way. " +
		"If command fails, do what it says and run the same command again; it never starts a second copy. Call move_session without workspace again only when the command says so, because that makes another workspace"

	scuttleNext = "Scuttle moves this thread itself, and hatch sends the repository. " +
		"1. Run command in your shell with a timeout of 10 minutes, exactly as it is. It prints the directory the repository is in there. If it fails, do what it says and run it again. " +
		"2. Call Scuttle's scuttle_environment_links and find workspace %[1]s. If it isn't there, the owner signs Scuttle in on the workspace's page in hatch first. " +
		"3. Call scuttle_thread_handoff without threadId, with that environment as targetEnvironmentId, the directory as targetCwd, and what is left to do as message. " +
		"4. Give the owner the link it answers and end your turn: the thread moves when your turn ends. " +
		"If scuttle_thread_handoff refuses to move your own thread, this computer's Scuttle is too old for that: tell the owner to move the thread to %[1]s from the thread's menu, into that directory, before the computer sleeps"

	t3Next = "T3 Code moves this thread itself, with its unpushed and uncommitted work, so there is no command to run. " +
		"1. Call T3's t3_environment_links and find workspace %[1]s. " +
		"2. If it isn't linked, ask the owner before you link it: a link lets this computer control the workspace's T3 for 30 days. " +
		"If they agree, run on the workspace, in a clone of this repository, `t3 project add .` and `t3 auth pairing create --json`, then on this computer `t3 environment link <url> --pairing-code <code> --access full-access`. This computer must reach that url; an SSH tunnel to the workspace's T3 port may do, which hatch hasn't tested. Never show the code to anyone. " +
		"3. Call t3_thread_handoff with its environmentId, and what is left to do as continuationPrompt. " +
		"4. Tell the owner to accept the card T3 shows in this thread, before this computer sleeps: the thread moves only then. Never accept it for them. End your turn"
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

func (a App) Harness() string              { return a.harness }
func (a App) Next(workspace string) string { return fmt.Sprintf(a.next, workspace) }
func (a App) Command(to Move) string {
	if a.files == "" {
		return ""
	}
	return to.command(a.harness, a.files, "")
}

const moveEnd = "HATCH_MOVE"

func (to Move) command(harness, export, link string) string {
	args := quote([]string{harness, to.Workspace, to.Host, strconv.Itoa(to.Port), to.HostKey, to.Directory, link})
	script := strings.TrimPrefix(common, "#!/bin/bash\n") + work + stays + export + move
	return "bash -s -- " + args + " <<'" + moveEnd + "'\n{\n" + script + "exit 0\n} </dev/null\n" + moveEnd + "\n"
}
