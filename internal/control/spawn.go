package control

import (
	"strings"
	"time"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	spawnedTaskAnnotation = "hatch.harville.dev/spawned-task"
	spawnedFromAnnotation = "hatch.harville.dev/spawned-from"
)

// Spawned is what a workspace that spawn_agent made remembers: its first
// task, and the workspace and directory its work came from, if any.
type Spawned struct {
	Task      task.ID
	Workspace workspace.Name
	Directory string
}

// WithSpawned returns sb marked as s, deleted once its time to live ends.
func WithSpawned(sb *agentsv1beta1.Sandbox, s Spawned) *agentsv1beta1.Sandbox {
	sb = sb.DeepCopy()
	annotate(sb, spawnedTaskAnnotation, string(s.Task))
	if s.Workspace != "" {
		annotate(sb, spawnedFromAnnotation, string(s.Workspace)+":"+s.Directory)
	}
	deleteAtShutdown(sb)
	return sb
}

func deleteAtShutdown(sb *agentsv1beta1.Sandbox) {
	if sb.Spec.ShutdownTime != nil {
		remove := agentsv1beta1.ShutdownPolicyDelete
		sb.Spec.ShutdownPolicy = &remove
	}
}

// SpawnedOf reads what WithSpawned recorded; ok is false for any other
// workspace.
func SpawnedOf(sb *agentsv1beta1.Sandbox) (s Spawned, ok bool) {
	id, err := task.ParseID(sb.Annotations[spawnedTaskAnnotation])
	if err != nil {
		return Spawned{}, false
	}
	ws, dir, _ := strings.Cut(sb.Annotations[spawnedFromAnnotation], ":")
	return Spawned{Task: id, Workspace: workspace.Name(ws), Directory: dir}, true
}

func deletedAt(sb *agentsv1beta1.Sandbox) *time.Time {
	if sb.Spec.ShutdownTime == nil || sb.Spec.ShutdownPolicy == nil || *sb.Spec.ShutdownPolicy != agentsv1beta1.ShutdownPolicyDelete {
		return nil
	}
	at := sb.Spec.ShutdownTime.UTC()
	return &at
}
