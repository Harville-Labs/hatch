// Package harness knows how to run each coding agent CLI headless: the
// arguments that start and resume a session with the prompt on stdin, how it
// reports whether it is signed in, how it signs in, and what its JSON events
// mean.
package harness

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A Harness is one coding agent CLI. Bins are the directories under the home
// directory its vendor's installer puts it in, searched after PATH.
type Harness struct {
	Name      string
	CLI       string
	Installer string
	Bins      []string
	Status    Status
	Login     []string
	start     func() []string
	resume    func(session string) []string
	event     func(line []byte) Event
}

// Status is how a harness reports whether it is signed in: Args exit 0 when
// it is and 1 when it isn't, unless NotSignedIn is set, in which case it is
// signed in unless the output holds NotSignedIn.
type Status struct {
	Args        []string
	NotSignedIn string
}

var ErrUnknown = errors.New("unknown harness; expected claude, codex or opencode")

// All are the harnesses crew runs, in the order it lists them.
var All = []Harness{
	{
		Name: "claude", CLI: "claude", Installer: "https://claude.ai/install.sh", Bins: []string{".local/bin", ".claude/local"},
		Status: Status{Args: []string{"auth", "status"}},
		Login:  []string{"auth", "login"},
		start: func() []string {
			return []string{"-p", "--verbose", "--output-format", "stream-json", "--permission-mode", "bypassPermissions"}
		},
		resume: func(session string) []string {
			return []string{"-p", "--verbose", "--output-format", "stream-json", "--permission-mode", "bypassPermissions", "--resume", session}
		},
		event: claudeEvent,
	},
	{
		Name: "codex", CLI: "codex", Installer: "https://chatgpt.com/codex/install.sh", Bins: []string{".local/bin", ".codex/bin"},
		Status: Status{Args: []string{"login", "status"}},
		Login:  []string{"login", "--device-auth"},
		start: func() []string {
			return []string{"exec", "--json", "--skip-git-repo-check", "--dangerously-bypass-approvals-and-sandbox", "-"}
		},
		resume: func(session string) []string {
			return []string{"exec", "resume", "--json", "--skip-git-repo-check", "--dangerously-bypass-approvals-and-sandbox", session, "-"}
		},
		event: codexEvent,
	},
	{
		Name: "opencode", CLI: "opencode", Installer: "https://opencode.ai/v2/install", Bins: []string{".opencode/bin"},
		Status: Status{Args: []string{"auth", "list"}, NotSignedIn: "No authenticated integrations"},
		Login:  []string{"auth", "login"},
		start:  func() []string { return []string{"run", "--format", "json", "--auto"} },
		resume: func(session string) []string {
			return []string{"run", "--format", "json", "--auto", "--session", session}
		},
		event: opencodeEvent,
	},
}

// Named finds a harness by name.
func Named(name string) (Harness, error) {
	i := slices.IndexFunc(All, func(h Harness) bool { return h.Name == name })
	if i < 0 {
		return Harness{}, fmt.Errorf("harness %q: %w", name, ErrUnknown)
	}
	return All[i], nil
}

// Names lists every harness's name.
func Names() []string {
	names := make([]string, 0, len(All))
	for _, h := range All {
		names = append(names, h.Name)
	}
	return names
}

// Args are the arguments that run one turn with the prompt on stdin: a new
// session when session is empty, or else a follow-up in that session.
func (h Harness) Args(session string) []string {
	if session == "" {
		return h.start()
	}
	return h.resume(session)
}

// Event reads one line of the harness's JSON output. A line that isn't one of
// its events is an empty Event.
func (h Harness) Event(line []byte) Event {
	return h.event(line)
}

// SignedIn reads the answer of the harness's Status command: its exit code
// and output.
func (h Harness) SignedIn(exitCode int, output []byte) (bool, error) {
	if h.Status.NotSignedIn != "" {
		if exitCode != 0 {
			return false, fmt.Errorf("%s %s exited %d", h.CLI, strings.Join(h.Status.Args, " "), exitCode)
		}
		return !strings.Contains(string(output), h.Status.NotSignedIn), nil
	}
	switch exitCode {
	case 0:
		return true, nil
	case 1:
		return false, nil
	}
	return false, fmt.Errorf("%s %s exited %d", h.CLI, strings.Join(h.Status.Args, " "), exitCode)
}
