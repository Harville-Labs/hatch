package control

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	checkpointPrefix   = "hatch-cp-"
	checkpointSourceAt = "hatch.harville.dev/checkpoint-of"
	checkpointDiskAt   = "hatch.harville.dev/checkpoint-disk"

	snapshotGroup = "snapshot.storage.k8s.io"
	snapshotKind  = "VolumeSnapshot"
)

var (
	// SnapshotResource is the CSI snapshot API that keeps checkpoints.
	SnapshotResource = schema.GroupVersionResource{Group: snapshotGroup, Version: "v1", Resource: "volumesnapshots"}

	ErrCheckpointsOff     = errors.New("this hatch has no checkpoints; your administrator turns them on with workspaces.checkpoints.snapshotClassName")
	ErrNoCheckpoint       = errors.New("you have no checkpoint of that name; list_checkpoints lists them")
	ErrCheckpointExists   = errors.New("you already have a checkpoint of that name")
	ErrTooManyCheckpoints = errors.New("you have as many checkpoints as hatch keeps for a User; delete one first")
	ErrCheckpointFailed   = errors.New("the storage driver couldn't take this checkpoint; delete it and make another")
	ErrCheckpointDisk     = errors.New("disk is smaller than the checkpoint's; leave it empty to use the checkpoint's size")
	ErrCheckpointRepo     = errors.New("fromCheckpoint starts from a home that is already set up, so it takes no repo, branch or setup, and no template that has them")
)

// Checkpoints is how snapshots of home volumes are taken. An empty
// SnapshotClass turns them off.
type Checkpoints struct {
	SnapshotClass string `json:"snapshotClass"`
	MaxPerUser    int    `json:"maxPerUser"`
}

func (c Checkpoints) On() bool { return c.SnapshotClass != "" }

type CheckpointInput struct {
	Workspace string `json:"workspace" jsonschema:"workspace whose home directory to save; it may run or sleep"`
	Name      string `json:"name,omitempty" jsonschema:"name for the checkpoint: lowercase letters, digits or '-'; empty picks one"`
}

type CheckpointNameInput struct {
	Name string `json:"name" jsonschema:"checkpoint name"`
}

type Checkpoint struct {
	Name      string `json:"name" jsonschema:"what create_workspace takes as fromCheckpoint"`
	Workspace string `json:"workspace" jsonschema:"the workspace it was taken of"`
	Disk      string `json:"disk" jsonschema:"size of the home volume it holds, and the least a workspace made from it needs"`
	Created   string `json:"created"`
	Ready     bool   `json:"ready" jsonschema:"whether the storage driver has finished it. A workspace made from one that isn't ready starts once it is"`
	Error     string `json:"error,omitempty" jsonschema:"what the storage driver last reported going wrong"`
	Warning   string `json:"warning,omitempty"`
}

type CheckpointList struct {
	Checkpoints []Checkpoint `json:"checkpoints"`
}

// CheckpointObject is the name of the VolumeSnapshot that holds owner's
// checkpoint name. A User's name has no dot, so no owner's prefix starts
// another's, which the chart's admission policies rely on.
func CheckpointObject(owner, name workspace.Name) string {
	return checkpointPrefix + string(owner) + "." + string(name)
}

// Checkpoint builds the VolumeSnapshot of sb's home volume.
func (c Config) Checkpoint(owner, name workspace.Name, sb *agentsv1beta1.Sandbox) *unstructured.Unstructured {
	snapshot := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": snapshotGroup + "/v1",
		"kind":       snapshotKind,
		"spec": map[string]any{
			"volumeSnapshotClassName": c.Checkpoints.SnapshotClass,
			"source":                  map[string]any{"persistentVolumeClaimName": HomeVolume + "-" + sb.Name},
		},
	}}
	snapshot.SetName(CheckpointObject(owner, name))
	snapshot.SetLabels(map[string]string{workspace.OwnerLabel: string(owner)})
	disk := homeDisk(sb)
	snapshot.SetAnnotations(map[string]string{checkpointSourceAt: sb.Name, checkpointDiskAt: disk.String()})
	return snapshot
}

func homeDisk(sb *agentsv1beta1.Sandbox) resource.Quantity {
	for _, v := range sb.Spec.VolumeClaimTemplates {
		if v.Name == HomeVolume {
			return v.Spec.Resources.Requests[corev1.ResourceStorage]
		}
	}
	return resource.Quantity{}
}

func CheckpointView(owner workspace.Name, snapshot *unstructured.Unstructured) Checkpoint {
	ready, _, _ := unstructured.NestedBool(snapshot.Object, "status", "readyToUse")
	failure, _, _ := unstructured.NestedString(snapshot.Object, "status", "error", "message")
	at := snapshot.GetAnnotations()
	return Checkpoint{
		Name:      strings.TrimPrefix(snapshot.GetName(), checkpointPrefix+string(owner)+"."),
		Workspace: at[checkpointSourceAt],
		Disk:      at[checkpointDiskAt],
		Created:   snapshot.GetCreationTimestamp().UTC().Format(time.RFC3339),
		Ready:     ready,
		Error:     failure,
	}
}

func CheckpointViews(owner workspace.Name, snapshots []unstructured.Unstructured) CheckpointList {
	list := CheckpointList{Checkpoints: []Checkpoint{}}
	for i := range snapshots {
		list.Checkpoints = append(list.Checkpoints, CheckpointView(owner, &snapshots[i]))
	}
	slices.SortFunc(list.Checkpoints, func(a, b Checkpoint) int {
		return cmp.Or(strings.Compare(b.Created, a.Created), strings.Compare(a.Name, b.Name))
	})
	return list
}

// FromCheckpoint makes sb's home volume start as a copy of snapshot. sized
// says whether the caller chose the disk; otherwise it grows to fit.
func FromCheckpoint(sb *agentsv1beta1.Sandbox, owner workspace.Name, snapshot *unstructured.Unstructured, sized bool) error {
	view := CheckpointView(owner, snapshot)
	if view.Error != "" && !view.Ready {
		return fmt.Errorf("checkpoint %s: %w: %s", view.Name, ErrCheckpointFailed, view.Error)
	}
	least, err := resource.ParseQuantity(view.Disk)
	if err != nil {
		return fmt.Errorf("checkpoint %s has no readable %s annotation: %w", view.Name, checkpointDiskAt, err)
	}
	for i := range sb.Spec.VolumeClaimTemplates {
		v := &sb.Spec.VolumeClaimTemplates[i]
		if v.Name != HomeVolume {
			continue
		}
		if disk := v.Spec.Resources.Requests[corev1.ResourceStorage]; disk.Cmp(least) < 0 {
			if sized {
				return fmt.Errorf("checkpoint %s holds %s: %w", view.Name, view.Disk, ErrCheckpointDisk)
			}
			v.Spec.Resources.Requests[corev1.ResourceStorage] = least
		}
		group := snapshotGroup
		v.Spec.DataSource = &corev1.TypedLocalObjectReference{APIGroup: &group, Kind: snapshotKind, Name: snapshot.GetName()}
	}
	return nil
}
