package login

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A Harness is how a workspace signs in to one Remote Control harness. File is
// its login file under the home directory, which holds a login when it isn't
// empty; a harness without one is checked with its CLI: Status, which exits 0
// when it is signed in and 1 when it isn't, or else OpenCode's provider list.
// Login is the sign-in command hatch runs, or nil when it can't run one;
// UserCode finds the one-time code a device sign-in prints. Logout is the sign-out command, or
// nil to empty File. Link is where the links its Remote Control prints to its
// environment must start, or "" when hatch reads none. App is where its owner
// opens the app that drives it. Pairs is set when its owner pairs each phone or
// browser with a one-time link hatch asks its running server for.
type Harness struct {
	Name     string
	CLI      string
	File     string
	Status   []string
	Login    []string
	UserCode *regexp.Regexp
	Logout   []string
	Link     string
	App      string
	Pairs    bool
}

// DeviceCode is the one-time code a device sign-in prints at the end of a line.
var DeviceCode = regexp.MustCompile(`(?:^|\s)([A-Z0-9]{4}-[A-Z0-9]{4,5})$`)

// Harnesses are the harnesses a workspace signs in to, in the order the API
// accepts them for Remote Control.
var Harnesses = []Harness{
	{Name: "claude", CLI: "claude", File: ".claude/.credentials.json", Login: []string{"claude", "auth", "login"}, Link: "https://claude.ai/code", App: "https://claude.ai/code"},
	{Name: "codex", CLI: "codex", File: ".codex/auth.json", Login: []string{"codex", "login", "--device-auth"}, UserCode: DeviceCode, Logout: []string{"codex", "logout"}, App: "https://chatgpt.com/codex"},
	{Name: "t3", CLI: "t3", File: ".t3/userdata/secrets/cloud-relay-environment-credential.bin", Login: []string{"t3", "up", "--connect", "--yes", "--headless"}, UserCode: DeviceCode, App: "https://app.t3.codes"},
	{Name: "opencode", CLI: "opencode", Pairs: true},
	{Name: "antigravity", CLI: "agy", Status: []string{"login", "--status"}, Login: []string{"agy", "login", "--no-browser"}, Logout: []string{"agy", "logout"}, App: "https://antigravity.google.com"},
}

// HarnessNamed finds a harness by name.
func HarnessNamed(name string) (Harness, bool) {
	i := slices.IndexFunc(Harnesses, func(h Harness) bool { return h.Name == name })
	if i < 0 {
		return Harness{}, false
	}
	return Harnesses[i], true
}

// SignedIn is what a workspace knows of a harness's login.
type SignedIn string

const (
	Yes     SignedIn = "yes"
	No      SignedIn = "no"
	Unknown SignedIn = "unknown"
)

// Run runs a CLI and returns its output; a command that can't start or exits
// non-zero returns an error.
type Run func(ctx context.Context, name string, args ...string) ([]byte, error)

const noIntegrations = "No authenticated integrations"

// Check reports whether home holds a login for h. OpenCode has no login file:
// it is signed in once a credential named *_API_KEY is in env, the directory
// of the User's credentials, from which every session exports them, or
// `opencode auth list` lists an integration, or its config sets a provider.
func (h Harness) Check(ctx context.Context, home fs.FS, env fs.FS, run Run) SignedIn {
	if h.File != "" {
		info, err := fs.Stat(home, h.File)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return Yes
		}
		return No
	}
	if h.Status != nil {
		return h.checkStatus(ctx, run)
	}
	if entries, err := fs.ReadDir(env, "."); err == nil {
		if slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return strings.HasSuffix(e.Name(), "_API_KEY") }) {
			return Yes
		}
	}
	out, err := run(ctx, h.CLI, "auth", "list", "--standalone")
	switch {
	case err != nil:
		return Unknown
	case bytes.Contains(out, []byte(noIntegrations)):
		return h.configuredProvider(ctx, run)
	case len(bytes.TrimSpace(out)) > 0:
		return Yes
	}
	return Unknown
}

// configuredProvider is Yes when OpenCode lists a model of a provider its
// config sets, such as a keyless model server, No when it lists only its own
// free models, and Unknown when it can't list them, so a slow start doesn't
// stop a running session. `models` reads every config OpenCode does: its global
// directory, OPENCODE_CONFIG, which hatch's model servers set, and the rest.
func (h Harness) configuredProvider(ctx context.Context, run Run) SignedIn {
	out, err := run(ctx, h.CLI, "models", "--standalone")
	if err != nil {
		return Unknown
	}
	for line := range strings.Lines(string(out)) {
		provider, _, found := strings.Cut(strings.TrimSpace(line), "/")
		if found && provider != "" && provider != "opencode" {
			return Yes
		}
	}
	return No
}

func (h Harness) checkStatus(ctx context.Context, run Run) SignedIn {
	_, err := run(ctx, h.CLI, h.Status...)
	var exit interface{ ExitCode() int }
	switch {
	case err == nil:
		return Yes
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return No
	}
	return Unknown
}

// LoginFile is h's login file in home, or "" when it has none.
func (h Harness) LoginFile(home string) string {
	if h.File == "" {
		return ""
	}
	return path.Join(home, h.File)
}

// RemoveLogin empties h's login file in place, as Logout does.
func (h Harness) RemoveLogin(home string) error {
	if h.File == "" {
		return nil
	}
	return Logout(h.LoginFile(home))
}

// Shell runs args in a login shell with home as HOME and working directory,
// so the CLI finds what every SSH session does: PATH and the User's
// credentials from profile.sh.
func Shell(ctx context.Context, home string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-lc", `exec "$0" "$@"`}, args...)...)
	cmd.Dir = home
	cmd.Env = append(cmd.Environ(), "HOME="+home)
	return cmd
}

// ShellRun runs a CLI with Shell, for at most timeout.
func ShellRun(home string, timeout time.Duration) Run {
	return func(ctx context.Context, name string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return Shell(ctx, home, append([]string{name}, args...)).Output()
	}
}
