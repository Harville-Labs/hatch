package api_test

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

// bumpGenerations makes the fake API server count spec changes as the real one does.
func bumpGenerations(cs *fake.Clientset) {
	cs.PrependReactor("create", "sandboxes", func(action k8stesting.Action) (bool, runtime.Object, error) {
		action.(k8stesting.CreateAction).GetObject().(*agentsv1beta1.Sandbox).Generation = 1
		return false, nil, nil
	})
	cs.PrependReactor("update", "sandboxes", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() == "" {
			action.(k8stesting.UpdateAction).GetObject().(*agentsv1beta1.Sandbox).Generation++
		}
		return false, nil, nil
	})
}

func setSuspended(t *testing.T, cs *fake.Clientset, observed int64) {
	t.Helper()
	sandboxes := cs.AgentsV1beta1().Sandboxes(namespace)
	sb, err := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionSuspended), Status: metav1.ConditionTrue, Reason: "PodTerminated", ObservedGeneration: observed}}
	if _, err := sandboxes.UpdateStatus(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func operatingMode(t *testing.T, cs *fake.Clientset) agentsv1beta1.SandboxOperatingMode {
	t.Helper()
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return sb.Spec.OperatingMode
}

func TestANewImageWaitsForTheStopOfItsOwnSuspendNotAStaleOne(t *testing.T) {
	svc, cs, _ := newService(t, newUser("ada", 3, "8"))
	svc.RestartTimeout = 5 * time.Second
	bumpGenerations(cs)
	if _, err := svc.Create(context.Background(), "ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: image}}); err != nil {
		t.Fatal(err)
	}
	setSuspended(t, cs, 1)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := svc.Update(ctx, "ada", control.UpdateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:next"})
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("update returned before the pod of the new generation stopped (err %v), so the old pod would keep running", err)
	default:
	}
	if got := operatingMode(t, cs); got != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Fatalf("mode while the old pod stops = %s, want Suspended", got)
	}

	cancel()
	setSuspended(t, cs, 2)
	if err := <-done; err != nil {
		t.Fatalf("update after the caller went away = %v, want the restart to finish", err)
	}
	if got := operatingMode(t, cs); got != agentsv1beta1.SandboxOperatingModeRunning {
		t.Fatalf("mode after the restart = %s, want Running", got)
	}
}
