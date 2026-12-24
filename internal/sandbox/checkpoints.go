package sandbox

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// Checkpoints lists owner's VolumeSnapshots.
func (f *Fleet) Checkpoints(ctx context.Context, owner workspace.Name) ([]unstructured.Unstructured, error) {
	list, err := f.snapshots.List(ctx, metav1.ListOptions{LabelSelector: labels.SelectorFromSet(labels.Set{workspace.OwnerLabel: string(owner)}).String()})
	if err != nil {
		return nil, fmt.Errorf("list checkpoints: %w", err)
	}
	return list.Items, nil
}

func (f *Fleet) CreateCheckpoint(ctx context.Context, snapshot *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	created, err := f.snapshots.Create(ctx, snapshot, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil, control.ErrCheckpointExists
	}
	if err != nil {
		return nil, fmt.Errorf("create volume snapshot %s: %w", snapshot.GetName(), err)
	}
	return created, nil
}

func (f *Fleet) DeleteCheckpoint(ctx context.Context, name string) error {
	if err := f.snapshots.Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete volume snapshot %s: %w", name, err)
	}
	return nil
}
