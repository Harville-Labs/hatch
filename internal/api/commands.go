package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const maxOutput = 40 << 10

var (
	ErrCommandID   = errors.New("a command id is <workspace>.<command>, as run_command answered it")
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
	Workspace string `json:"workspace" jsonschema:"workspace name; one that is asleep wakes first"`
	Command   string `json:"command" jsonschema:"shell command, run by bash as the workspace's user with its credentials and PATH; it gets no terminal and no input"`
	Directory string `json:"directory,omitempty" jsonschema:"where to run it, absolute or under the home directory, such as work/app; empty means the home directory"`
	Timeout   string `json:"timeout,omitempty" jsonschema:"kill it after this long, up to 24h; empty means 10m"`
	Wait      *int   `json:"wait,omitempty" jsonschema:"seconds to wait for it to finish, 0 to 60; empty means 45. One still running then keeps running, and get_command follows it; 0 starts it in the background"`
}

type GetCommandInput struct {
	ID   string `json:"id" jsonschema:"the id run_command answered"`
	Wait int    `json:"wait,omitempty" jsonschema:"seconds to wait for it to finish, 0 to 60"`
	Stop bool   `json:"stop,omitempty" jsonschema:"stop it and every process it started"`
}

type ReadFileInput struct {
	Workspace string `json:"workspace" jsonschema:"workspace name; one that is asleep wakes first"`
	Path      string `json:"path" jsonschema:"absolute, or under the home directory, such as work/app/main.go"`
	Offset    int64  `json:"offset,omitempty" jsonschema:"byte to start at; nextOffset of the last answer reads on"`
	Limit     int64  `json:"limit,omitempty" jsonschema:"most bytes to read, up to 524288; empty means 65536"`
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
		v, err := c.Run(ctx, command.RunInput{Command: in.Command, Directory: in.Directory, Timeout: in.Timeout, Wait: in.Wait})
		v.ID, v.Output = in.Workspace+"."+v.ID, task.Clean(v.Output, maxOutput)
		return v, err
	})
}

func (s *Service) GetCommand(ctx context.Context, caller workspace.Name, in GetCommandInput) (command.View, error) {
	ws, id, ok := strings.Cut(in.ID, ".")
	name, err := workspace.ParseName(ws)
	if !ok || err != nil {
		return command.View{}, ErrCommandID
	}
	p, err := taskBackend{s: s, caller: caller}.running(ctx, name)
	if err != nil {
		return command.View{}, err
	}
	client := s.CommandClient(p.addr, p.token)
	var v command.View
	if in.Stop {
		v, err = client.Stop(ctx, id)
	} else {
		v, err = client.Get(ctx, id, in.Wait)
	}
	v.ID, v.Output = in.ID, task.Clean(v.Output, maxOutput)
	return v, commandError(name, err)
}

func (s *Service) ReadFile(ctx context.Context, caller workspace.Name, in ReadFileInput) (command.File, error) {
	return inWorkspace(ctx, s, caller, in.Workspace, func(c *command.Client) (command.File, error) {
		return c.Read(ctx, command.ReadInput{Path: in.Path, Offset: in.Offset, Limit: in.Limit})
	})
}

func (s *Service) WriteFile(ctx context.Context, caller workspace.Name, in WriteFileInput) (command.Written, error) {
	return inWorkspace(ctx, s, caller, in.Workspace, func(c *command.Client) (command.Written, error) {
		return c.Write(ctx, command.WriteInput{Path: in.Path, Content: in.Content, Encoding: in.Encoding, Append: in.Append, Executable: in.Executable})
	})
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

func (s *Service) addCommandTools(server *mcp.Server, known map[string]bool, user workspace.Name) {
	addTool(server, known, &mcp.Tool{
		Name: "run_command", Annotations: &mcp.ToolAnnotations{DestructiveHint: hint(true), OpenWorldHint: hint(true)},
		Description: "Run a shell command in one of your workspaces and get its output and exit code, without SSH. " +
			"It answers when the command finishes, or after wait seconds with state running: then get_command follows or stops it. A command keeps its workspace awake while it runs, and ends when the workspace sleeps or restarts.",
	}, tool(user, s.RunCommand))
	addTool(server, known, &mcp.Tool{
		Name: "get_command", Annotations: idempotent,
		Description: "Show a command run_command started: its state, exit code and output so far. With wait it answers once the command finishes; with stop it stops it.",
	}, tool(user, s.GetCommand))
	addTool(server, known, &mcp.Tool{
		Name: "read_file", Annotations: readOnly,
		Description: "Read a file in one of your workspaces. A long one comes in parts: pass nextOffset as offset to read on.",
	}, tool(user, s.ReadFile))
	addTool(server, known, &mcp.Tool{
		Name: "write_file", Annotations: destructive,
		Description: "Write a file in one of your workspaces, replacing it whole or appending to it.",
	}, tool(user, s.WriteFile))
}
