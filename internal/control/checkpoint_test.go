package control_test

import (
	"errors"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestAFailedCheckpointStartsNoWorkspace(t *testing.T) {
	snapshot := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": control.CheckpointObject("ada", "broken")},
		"status":   map[string]any{"readyToUse": false, "error": map[string]any{"message": "no space"}},
	}}
	if view := control.CheckpointView("ada", snapshot); view.Name != "broken" || view.Error != "no space" || view.Ready {
		t.Errorf("CheckpointView = %+v", view)
	}
	if err := control.FromCheckpoint(&agentsv1beta1.Sandbox{}, "ada", snapshot, false); !errors.Is(err, control.ErrCheckpointFailed) {
		t.Errorf("FromCheckpoint = %v, want ErrCheckpointFailed", err)
	}
}
