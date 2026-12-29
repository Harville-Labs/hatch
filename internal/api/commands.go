package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrCommandID   = errors.New("a command id is <workspace>.<command>, as run_command answered it")
	ErrReadMode    = errors.New("read by line and lines, or by offset and limit, not both")
	ErrNoCommands  = errors.New("its image is older than hatch's command tools: sleep and wake it to start hatch's current workspace image, or update_workspace it with image default if it is pinned")
	ErrCommandPeer = errors.New("hatch lost its command server; a command it was running may still run, so check before you run it again")
)

// CommandClient reaches the command server of a workspace at addr.
type CommandClient func(addr netip.AddrPort, token string) *command.Client

// HTTPCommands reaches each workspace's command server over HTTP, bounded by
// timeout, which must outlast command.MaxWait.
func HTTPCommands(timeout time.Duration) CommandClient {
	client := peerClient(timeout)
	return func(addr netip.AddrPort, token string) *command.Client {
		return &command.Client{HTTP: client, Base: "http://" + addr.String(), Token: token}
	}
}

type RunCommandInput struct {
	Workspace      string `json:"workspace" jsonschema:"workspace name; one that is asleep wakes first"`
	Command        string `json:"command" jsonschema:"shell command, run by bash as the workspace's user with its credentials and PATH"`
	Directory      string `json:"directory,omitempty" jsonschema:"where to run it, absolute or under the home directory, such as work/app; empty means the home directory"`
	Timeout        string `json:"timeout,omitempty" jsonschema:"kill it after this long, up to 24h; empty means 10m, so raise it for a server or a terminal you keep"`
	Wait           *int   `json:"wait,omitempty" jsonschema:"seconds to wait for it to finish, 0 to 60; empty means 45. One still running then keeps running, and get_command follows it; 0 starts it in the background"`
	WaitFor        string `json:"waitFor,omitempty" jsonschema:"regular expression (Go RE2; ^ and $ match at each line, and $ where the output ends for now): answer as soon as output matches it, such as 'listening on' for a server you start, and leave the command running"`
	Stdin          string `json:"stdin,omitempty" jsonschema:"text to feed the command, up to 512 KiB, and then end of input; empty gives it no input"`
	Terminal       bool   `json:"terminal,omitempty" jsonschema:"run it on a 120x40 terminal that send_input types into, for a REPL, a prompt or a debugger; not with stdin or separateStderr"`
	SeparateStderr bool   `json:"separateStderr,omitempty" jsonschema:"answer stderr in a field of its own instead of mixed into output in the order written; waitFor and since then see stdout only"`
}

type GetCommandInput struct {
	ID      string `json:"id" jsonschema:"the id run_command or list_commands answered"`
	Wait    *int   `json:"wait,omitempty" jsonschema:"seconds to wait, 0 to 60, until it finishes, or with since until it prints something; empty means 0, or 45 with waitFor"`
	WaitFor string `json:"waitFor,omitempty" jsonschema:"regular expression as run_command takes: answer as soon as output matches it, looking from since, or from the start without it"`
	Since   *int64 `json:"since,omitempty" jsonschema:"nextOffset of an earlier answer: output then holds only what came after it"`
	Stop    bool   `json:"stop,omitempty" jsonschema:"stop it and every process it started"`
}

type SendInputInput struct {
	ID      string `json:"id" jsonschema:"the id run_command or list_commands answered, of a running command started with terminal"`
	Input   string `json:"input,omitempty" jsonschema:"text to type, up to 4 KiB"`
	Key     string `json:"key,omitempty" jsonschema:"key to press after input"`
	Enter   bool   `json:"enter,omitempty" jsonschema:"press Enter last, as a line of input needs"`
	Wait    *int   `json:"wait,omitempty" jsonschema:"most seconds to wait for output, 0 to 60; empty means 5, or 45 with waitFor"`
	Since   *int64 `json:"since,omitempty" jsonschema:"nextOffset of an earlier answer: output then holds all that came after it, not only what came after you typed"`
	WaitFor string `json:"waitFor,omitempty" jsonschema:"regular expression as run_command takes: answer as soon as what is printed after you type matches it, such as the next prompt. The terminal shows what you type too, so pick one your input doesn't match"`
}

type ListCommandsInput struct {
	Workspace string `json:"workspace" jsonschema:"workspace name; it must be awake"`
}

type ReadFileInput struct {
	Workspace string `json:"workspace" jsonschema:"workspace name; one that is asleep wakes first"`
	Path      string `json:"path" jsonschema:"absolute, or under the home directory, such as work/app/main.go"`
	Line      int64  `json:"line,omitempty" jsonschema:"line to start at, counted from 1; nextLine of the last answer reads on. Not with offset or limit"`
	Lines     int64  `json:"lines,omitempty" jsonschema:"most lines to read; empty reads as many as fit in one answer"`
	Offset    int64  `json:"offset,omitempty" jsonschema:"byte to start at; nextOffset of the last answer reads on"`
	Limit     int64  `json:"limit,omitempty" jsonschema:"most bytes to read, up to 524288; empty means what fits in one answer, about 40000. Your client may cut or set aside an answer over 50000 characters, so leave it out unless you need more at once"`
}

type EditFileInput struct {
	Workspace string         `json:"workspace" jsonschema:"workspace name; one that is asleep wakes first"`
	Path      string         `json:"path" jsonschema:"absolute, or under the home directory, such as work/app/main.go"`
	Edits     []command.Edit `json:"edits" jsonschema:"replacements to make, in order; each sees what the ones before it changed"`
}

type WriteFileInput struct {
	Workspace  string `json:"workspace" jsonschema:"workspace name; one that is asleep wakes first"`
	Path       string `json:"path" jsonschema:"absolute, or under the home directory, such as work/app/main.go; missing directories are made"`
	Content    string `json:"content" jsonschema:"what the file holds, up to 512 KiB a call"`
	Encoding   string `json:"encoding,omitempty" jsonschema:"utf-8 or base64; empty means utf-8"`
	Append     bool   `json:"append,omitempty" jsonschema:"add content to the end of the file instead of replacing it"`
	Executable bool   `json:"executable,omitempty" jsonschema:"make the file executable"`
}

func (s *Service) RunCommand(ctx context.Context, caller workspace.Name, in RunCommandInput) (command.View, error) {
	return inWorkspace(ctx, s, caller, in.Workspace, func(c *command.Client) (command.View, error) {
		v, err := c.Run(ctx, command.RunInput{Command: in.Command, Directory: in.Directory, Timeout: in.Timeout, Wait: in.Wait,
			Stdin: in.Stdin, Terminal: in.Terminal, SeparateStderr: in.SeparateStderr, WaitFor: in.WaitFor})
		v.ID = in.Workspace + "." + v.ID
		return v.Clean(false), err
	})
}

func (s *Service) GetCommand(ctx context.Context, caller workspace.Name, in GetCommandInput) (command.View, error) {
	wait := 0
	switch {
	case in.Wait != nil:
		wait = *in.Wait
	case in.WaitFor != "":
		wait = command.DefaultWait
	}
	v, err := onCommand(ctx, s, caller, in.ID, func(c *command.Client, id string) (command.View, error) {
		switch {
		case in.Since != nil || in.WaitFor != "":
			return c.Follow(ctx, id, command.Follow{Since: in.Since, Wait: wait, WaitFor: in.WaitFor, Stop: in.Stop})
		case in.Stop:
			return c.Stop(ctx, id)
		}
		return c.Get(ctx, id, wait)
	})
	return v.Clean(in.Since != nil), err
}

func (s *Service) SendInput(ctx context.Context, caller workspace.Name, in SendInputInput) (command.View, error) {
	v, err := onCommand(ctx, s, caller, in.ID, func(c *command.Client, id string) (command.View, error) {
		return c.Type(ctx, id, command.TypeInput{Input: in.Input, Key: in.Key, Enter: in.Enter, Since: in.Since, Wait: in.Wait, WaitFor: in.WaitFor})
	})
	return v.Clean(true), err
}

func (s *Service) ListCommands(ctx context.Context, caller workspace.Name, in ListCommandsInput) (command.Listing, error) {
	name, err := workspace.ParseName(in.Workspace)
	if err != nil {
		return command.Listing{}, err
	}
	p, err := taskBackend{s: s, caller: caller}.running(ctx, name)
	if err != nil {
		return command.Listing{}, err
	}
	l, err := s.CommandClient(p.addr, p.token).List(ctx)
	if err != nil {
		return command.Listing{}, commandError(name, err)
	}
	l = l.Clean()
	for i := range l.Commands {
		l.Commands[i].ID = in.Workspace + "." + l.Commands[i].ID
	}
	return l, nil
}

func (s *Service) ReadFile(ctx context.Context, caller workspace.Name, in ReadFileInput) (command.File, error) {
	byLine := in.Line != 0 || in.Lines != 0
	if byLine && (in.Offset != 0 || in.Limit != 0) {
		return command.File{}, ErrReadMode
	}
	return inWorkspace(ctx, s, caller, in.Workspace, func(c *command.Client) (command.File, error) {
		if byLine {
			return c.ReadLines(ctx, command.LinesInput{Path: in.Path, Line: in.Line, Lines: in.Lines})
		}
		return c.Read(ctx, command.ReadInput{Path: in.Path, Offset: in.Offset, Limit: in.Limit})
	})
}

func (s *Service) EditFile(ctx context.Context, caller workspace.Name, in EditFileInput) (command.Edited, error) {
	return inWorkspace(ctx, s, caller, in.Workspace, func(c *command.Client) (command.Edited, error) {
		return c.Edit(ctx, command.EditInput{Path: in.Path, Edits: in.Edits})
	})
}

func (s *Service) WriteFile(ctx context.Context, caller workspace.Name, in WriteFileInput) (command.Written, error) {
	return inWorkspace(ctx, s, caller, in.Workspace, func(c *command.Client) (command.Written, error) {
		return c.Write(ctx, command.WriteInput{Path: in.Path, Content: in.Content, Encoding: in.Encoding, Append: in.Append, Executable: in.Executable})
	})
}

func onCommand(ctx context.Context, s *Service, caller workspace.Name, commandID string, op func(*command.Client, string) (command.View, error)) (command.View, error) {
	ws, id, ok := strings.Cut(commandID, ".")
	name, err := workspace.ParseName(ws)
	if !ok || err != nil {
		return command.View{}, ErrCommandID
	}
	p, err := taskBackend{s: s, caller: caller}.running(ctx, name)
	if err != nil {
		return command.View{}, err
	}
	v, err := op(s.CommandClient(p.addr, p.token), id)
	v.ID = commandID
	return v, commandError(name, err)
}

func inWorkspace[Out any](ctx context.Context, s *Service, caller workspace.Name, ws string, op func(*command.Client) (Out, error)) (Out, error) {
	var none Out
	name, err := workspace.ParseName(ws)
	if err != nil {
		return none, err
	}
	p, err := taskBackend{s: s, caller: caller}.awake(ctx, name)
	if err != nil {
		return none, err
	}
	out, err := op(s.CommandClient(p.addr, p.token))
	if err != nil {
		return none, commandError(name, err)
	}
	return out, nil
}

func commandError(name workspace.Name, err error) error {
	var transport *url.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, command.ErrNoServer):
		err = ErrNoCommands
	case errors.As(err, &transport):
		err = ErrCommandPeer
	}
	return fmt.Errorf("workspace %s: %w", name, err)
}
