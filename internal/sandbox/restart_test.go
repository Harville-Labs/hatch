package sandbox_test

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/idle"
)

func withImage(sb *agentsv1beta1.Sandbox, image string) *agentsv1beta1.Sandbox {
	sb.Spec.PodTemplate.Spec.Containers = []corev1.Container{{Name: "workspace", Image: image}}
	return sb
}

func podWithImage(p *corev1.Pod, image string) *corev1.Pod {
	p.Spec.Containers = []corev1.Container{{Name: "workspace", Image: image}}
	return p
}

func TestIdleFleetFindsPodsOlderThanTheirTemplate(t *testing.T) {
	stopped := idleSandbox("stopped", agentsv1beta1.SandboxOperatingModeSuspended, true, map[string]string{idle.RestartingAnnotation: idle.Yes})
	stopped.Generation = 4
	stopped.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionSuspended), Status: metav1.ConditionTrue, ObservedGeneration: 4}}
	stopping := idleSandbox("stopping", agentsv1beta1.SandboxOperatingModeSuspended, true, map[string]string{idle.RestartingAnnotation: idle.Yes})
	stopping.Generation = 4
	stopping.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionSuspended), Status: metav1.ConditionTrue, ObservedGeneration: 3}}
	fleet, _ := newIdleFleet(t,
		[]*agentsv1beta1.Sandbox{
			withImage(idleSandbox("old", agentsv1beta1.SandboxOperatingModeRunning, true, nil), "workspace:v2"),
			withImage(idleSandbox("new", agentsv1beta1.SandboxOperatingModeRunning, true, nil), "workspace:v2"),
			stopped, stopping,
		},
		podWithImage(pod("old", "uid-old", corev1.PodRunning, "10.0.0.1"), "workspace:v1"),
		podWithImage(pod("new", "uid-new", corev1.PodRunning, "10.0.0.2"), "workspace:v2"),
	)
	got, err := fleet.Workspaces(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][3]bool{"old": {true, false, false}, "new": {false, false, false}, "stopped": {false, true, true}, "stopping": {false, true, false}}
	for _, w := range got {
		if state := [3]bool{w.Outdated, w.Restarting, w.Stopped}; state != want[w.Name] {
			t.Errorf("%s: outdated, restarting, stopped = %v, want %v", w.Name, state, want[w.Name])
		}
	}
}

func TestIdleFleetRestartMarksTheSuspendAndResumeClearsIt(t *testing.T) {
	fleet, cs := newIdleFleet(t, []*agentsv1beta1.Sandbox{idleSandbox("dev", agentsv1beta1.SandboxOperatingModeRunning, true, map[string]string{idle.TimeoutAnnotation: "1h"})})
	get := func() *agentsv1beta1.Sandbox {
		sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return sb
	}
	if err := fleet.Restart(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	if sb := get(); sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended || sb.Annotations[idle.RestartingAnnotation] != idle.Yes {
		t.Fatalf("after Restart: mode %s, annotations %v", sb.Spec.OperatingMode, sb.Annotations)
	}
	if err := fleet.Resume(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	sb := get()
	if _, ok := sb.Annotations[idle.RestartingAnnotation]; sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning || ok {
		t.Fatalf("after Resume: mode %s, annotations %v", sb.Spec.OperatingMode, sb.Annotations)
	}
	if sb.Annotations[idle.TimeoutAnnotation] != "1h" {
		t.Fatalf("the patches changed another annotation: %v", sb.Annotations)
	}
}
