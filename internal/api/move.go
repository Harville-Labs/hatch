package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/spawn"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrMoveFromWorkspace = errors.New("this session already runs in a hatch workspace, so it carries on when the owner's computer is off; there is nothing to move")
	ErrMoveDirectory     = errors.New("directory must be the absolute path, on your computer, of the directory this session works in")
	ErrMoveShape         = errors.New("name and size are for a new workspace; leave them out when you name an existing one in workspace")
)

type MoveInput struct {
	Harness   string `json:"harness" jsonschema:"the harness you, the running session, are"`
	Directory string `json:"directory" jsonschema:"absolute path, on this computer, of the directory this session works in"`
	Workspace string `json:"workspace,omitempty" jsonschema:"move to this workspace of yours, which runs your harness's Remote Control; it is woken if it sleeps. Empty makes a new one"`
	Name      string `json:"name,omitempty" jsonschema:"name for the new workspace; empty picks one such as move-k3v9q2"`
	Size      string `json:"size,omitempty" jsonschema:"size of the new workspace, one of those get_quota lists; empty means the default size"`
}

// Moving is a workspace ready for a session, and what sends the session there.
type Moving struct {
	Workspace string `json:"workspace"`
	Command   string `json:"command" jsonschema:"shell command to run on this computer, exactly as it is"`
	Next      string `json:"next" jsonschema:"what to do now"`
}

// Move prepares a workspace for the session that calls it, and answers the
// command that sends the session's conversation and git work there.
func (s *Service) Move(ctx context.Context, caller workspace.Caller, in MoveInput) (Moving, error) {
	if caller.Workspace != "" {
		return Moving{}, ErrMoveFromWorkspace
	}
	mover, err := spawn.MoverNamed(in.Harness)
	if err != nil {
		return Moving{}, err
	}
	if !path.IsAbs(in.Directory) || strings.ContainsFunc(in.Directory, unicode.IsControl) {
		return Moving{}, ErrMoveDirectory
	}
	w, err := s.moveTo(ctx, caller.User, in)
	if err != nil {
		return Moving{}, err
	}
	h, _ := login.HarnessNamed(in.Harness)
	next := "make this your last step: run command in your shell with a timeout of 10 minutes, exactly as it is, and give the owner the link it prints. " +
		"Then stop working on this thread here: from that moment both copies would go their own way. " +
		"If command fails, do what it says and run the same command again; it never starts a second copy, and another move_session call would make another workspace"
	if w.DeletedAt != nil {
		next += fmt.Sprintf(". Tell the owner that workspace %s is deleted at %s, work included; update_workspace with ttl 0 keeps it", w.Name, w.DeletedAt.Format("2006-01-02 15:04 MST"))
	}
	return Moving{Workspace: w.Name, Next: next, Command: mover.Command(spawn.Move{
		Workspace: w.Name, Host: s.Config.Gateway.Host, Port: s.Config.Gateway.Port,
		HostKey: workspace.HostKeyLine(s.GatewayHostKey), Directory: in.Directory, Link: h.Link,
	})}, nil
}

func (s *Service) moveTo(ctx context.Context, caller workspace.Name, in MoveInput) (control.Workspace, error) {
	if in.Workspace == "" {
		if in.Name == "" {
			in.Name = "move-" + strings.ToLower(rand.Text()[:6])
		}
		w, err := s.Create(ctx, caller, control.CreateInput{Name: in.Name, WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{
			Size: in.Size, RemoteControl: []string{in.Harness},
		}})
		if errors.Is(err, control.ErrQuota) {
			err = fmt.Errorf("%w. To move without a new workspace, name one that list_workspaces shows with %s in remoteControl, in workspace", err, in.Harness)
		}
		return w, err
	}
	if in.Name != "" || in.Size != "" {
		return control.Workspace{}, ErrMoveShape
	}
	w, err := s.Get(ctx, caller, control.NameInput{Name: in.Workspace})
	switch {
	case err != nil:
		return w, err
	case !slices.Contains(w.RemoteControl, in.Harness):
		all := append(slices.Clone(w.RemoteControl), in.Harness)
		return w, fmt.Errorf("workspace %s doesn't run %s Remote Control, which the moved session needs: call update_workspace with remoteControl [%s], which restarts it, then move_session again; or leave workspace out to move to a new one", w.Name, in.Harness, strings.Join(all, ", "))
	case w.State == control.StateExpired:
		return w, fmt.Errorf("workspace %s is past its ttl: call update_workspace with a new ttl, then move_session again", w.Name)
	case w.State == control.StateSuspended:
		return s.Wake(ctx, caller, control.NameInput{Name: w.Name})
	}
	return w, nil
}

func (s *Service) addMoveTool(server *mcp.Server, known map[string]bool, caller workspace.Caller) {
	addTool(server, known, &mcp.Tool{
		Name: "move_session", Annotations: additive,
		Description: "Move this running session, conversation and work together, from the owner's computer to a hatch workspace, where it carries on while the computer is off. " +
			"Use it when the owner is about to leave or close the laptop and wants to keep going from a phone or another machine. " +
			"The repository goes along with its unpushed commits and uncommitted changes; files git ignores stay. " +
			"It wakes the workspace you name, or makes one that stays until it is deleted, and answers a shell command for you to run on this computer as your last step. " +
			"The command prints the link where the owner opens the moved session. " +
			"harness is one of: " + strings.Join(spawn.MoverNames(), ", ") + ". A session that already runs in a workspace has no need for it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MoveInput) (*mcp.CallToolResult, Moving, error) {
		out, err := s.Move(ctx, caller, in)
		return nil, out, err
	})
}
