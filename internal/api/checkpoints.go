package api

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	flushWait    = 20 * time.Second
	notFlushed   = "hatch couldn't flush the running workspace's disk first, so files written in the last seconds may be missing"
	flushSeconds = 15
)

func (s *Service) checkpointTools(server *mcp.Server, known map[string]bool, user workspace.Name) {
	if !s.Config.Checkpoints.On() {
		return
	}
	addTool(server, known, &mcp.Tool{
		Name: "create_checkpoint", Annotations: additive,
		Description: "Save a copy of a workspace's home directory as it is now, while it runs or sleeps. create_workspace with fromCheckpoint starts new workspaces from it: set one up once, then start as many as you need, or go back to before a risky change. It holds files, not running processes, and not Docker's images and containers.",
	}, tool(user, s.CreateCheckpoint))
	addTool(server, known, &mcp.Tool{
		Name: "list_checkpoints", Annotations: readOnly,
		Description: "List your checkpoints, newest first. They outlive the workspace they were taken of.",
	}, tool(user, s.ListCheckpoints))
	addTool(server, known, &mcp.Tool{
		Name: "delete_checkpoint", Annotations: destructive,
		Description: "Delete a checkpoint for good. Workspaces already started from it keep their files.",
	}, tool(user, s.DeleteCheckpoint))
}

func (s *Service) CreateCheckpoint(ctx context.Context, caller workspace.Name, in control.CheckpointInput) (control.Checkpoint, error) {
	if !s.Config.Checkpoints.On() {
		return control.Checkpoint{}, control.ErrCheckpointsOff
	}
	if in.Name == "" {
		in.Name = "cp-" + strings.ToLower(rand.Text()[:6])
	}
	name, err := workspace.ParseName(in.Name)
	if err != nil {
		return control.Checkpoint{}, fmt.Errorf("checkpoint name: %w", err)
	}
	sb, err := s.owned(ctx, caller, in.Workspace)
	if err != nil {
		return control.Checkpoint{}, err
	}
	if control.Requested(sb) {
		return control.Checkpoint{}, control.ErrRequested
	}
	defer s.lock(caller)()
	existing, err := s.Fleet.Checkpoints(ctx, caller)
	if err != nil {
		return control.Checkpoint{}, err
	}
	if slices.ContainsFunc(existing, func(o unstructured.Unstructured) bool { return o.GetName() == control.CheckpointObject(caller, name) }) {
		return control.Checkpoint{}, fmt.Errorf("checkpoint %s: %w", name, control.ErrCheckpointExists)
	}
	if len(existing) >= s.Config.Checkpoints.MaxPerUser {
		return control.Checkpoint{}, fmt.Errorf("%w (at most %d)", control.ErrTooManyCheckpoints, s.Config.Checkpoints.MaxPerUser)
	}
	flushed := sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended || s.flush(ctx, caller, workspace.Name(sb.Name))
	created, err := s.Fleet.CreateCheckpoint(ctx, s.Config.Checkpoint(caller, name, sb))
	if err != nil {
		return control.Checkpoint{}, err
	}
	view := control.CheckpointView(caller, created)
	if !flushed {
		view.Warning = notFlushed
	}
	return view, nil
}

func (s *Service) flush(ctx context.Context, caller, name workspace.Name) bool {
	ctx, cancel := context.WithTimeout(ctx, flushWait)
	defer cancel()
	p, err := taskBackend{s: s, caller: caller}.running(ctx, name)
	if err != nil || s.CommandClient == nil {
		return false
	}
	wait := flushSeconds
	v, err := s.CommandClient(p.addr, p.token).Run(ctx, command.RunInput{Command: "sync -f .", Wait: &wait, Internal: true})
	return err == nil && v.ExitCode != nil && *v.ExitCode == 0
}

func (s *Service) ListCheckpoints(ctx context.Context, caller workspace.Name, _ struct{}) (control.CheckpointList, error) {
	snapshots, err := s.checkpoints(ctx, caller)
	return control.CheckpointViews(caller, snapshots), err
}

func (s *Service) DeleteCheckpoint(ctx context.Context, caller workspace.Name, in control.CheckpointNameInput) (control.CheckpointList, error) {
	snapshot, err := s.checkpoint(ctx, caller, in.Name)
	if err != nil {
		return control.CheckpointList{}, err
	}
	if err := s.Fleet.DeleteCheckpoint(ctx, snapshot.GetName()); err != nil {
		return control.CheckpointList{}, err
	}
	left, err := s.checkpoints(ctx, caller)
	left = slices.DeleteFunc(left, func(o unstructured.Unstructured) bool { return o.GetName() == snapshot.GetName() })
	return control.CheckpointViews(caller, left), err
}

func (s *Service) checkpoints(ctx context.Context, caller workspace.Name) ([]unstructured.Unstructured, error) {
	if !s.Config.Checkpoints.On() {
		return nil, control.ErrCheckpointsOff
	}
	return s.Fleet.Checkpoints(ctx, caller)
}

func (s *Service) checkpoint(ctx context.Context, caller workspace.Name, name string) (*unstructured.Unstructured, error) {
	snapshots, err := s.checkpoints(ctx, caller)
	if err != nil {
		return nil, err
	}
	for i := range snapshots {
		if snapshots[i].GetName() == control.CheckpointObject(caller, workspace.Name(name)) {
			return &snapshots[i], nil
		}
	}
	return nil, fmt.Errorf("checkpoint %q: %w", name, control.ErrNoCheckpoint)
}

func (s *Service) startFrom(ctx context.Context, caller workspace.Name, in control.CreateInput, sb *agentsv1beta1.Sandbox) error {
	if in.FromCheckpoint == "" {
		return nil
	}
	if in.Repo != "" || in.Branch != "" || in.Setup != "" {
		return control.ErrCheckpointRepo
	}
	snapshot, err := s.checkpoint(ctx, caller, in.FromCheckpoint)
	if err != nil {
		return err
	}
	return control.FromCheckpoint(sb, caller, snapshot, in.Disk != "")
}
