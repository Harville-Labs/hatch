package sandbox_test

import (
	"context"
	"net/netip"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	kubefake "k8s.io/client-go/kubernetes/fake"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func idleSandbox(name string, mode agentsv1beta1.SandboxOperatingMode, labeled bool, annotations map[string]string, podIPs ...string) *agentsv1beta1.Sandbox {
	sb := &agentsv1beta1.Sandbox{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   namespace,
			UID:         types.UID("uid-" + name),
			Annotations: annotations,
		},
		Spec:   agentsv1beta1.SandboxSpec{OperatingMode: mode},
		Status: agentsv1beta1.SandboxStatus{PodIPs: podIPs},
	}
	if labeled {
		sb.Labels = map[string]string{workspace.Label: "true"}
	}
	return sb
}

func pod(name string, owner types.UID, phase corev1.PodPhase, ip string) *corev1.Pod {
	controller := true
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Status:     corev1.PodStatus{Phase: phase, PodIP: ip},
	}
	if owner != "" {
		p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "agents.x-k8s.io/v1beta1", Kind: "Sandbox", Name: name, UID: owner, Controller: &controller}}
	}
	return p
}

func newIdleFleet(t *testing.T, sandboxes []*agentsv1beta1.Sandbox, pods ...*corev1.Pod) (*sandbox.IdleFleet, *fake.Clientset) {
	t.Helper()
	cs := fake.NewSimpleClientset()
	gvr := agentsv1beta1.GroupVersion.WithResource("sandboxes")
	for _, sb := range sandboxes {
		if err := cs.Tracker().Create(gvr, sb, namespace); err != nil {
			t.Fatal(err)
		}
	}
	kube := kubefake.NewClientset()
	for _, p := range pods {
		if err := kube.Tracker().Add(p); err != nil {
			t.Fatal(err)
		}
	}
	return sandbox.NewIdleFleet(cs, kube, namespace), cs
}

func TestIdleFleetWorkspaces(t *testing.T) {
	deleting := pod("gone", "uid-gone", corev1.PodRunning, "10.0.0.9")
	now := metav1.Now()
	deleting.DeletionTimestamp = &now
	fleet, _ := newIdleFleet(t,
		[]*agentsv1beta1.Sandbox{
			idleSandbox("dev", agentsv1beta1.SandboxOperatingModeRunning, true, map[string]string{idle.TimeoutAnnotation: "20s"}, "10.0.0.66"),
			idleSandbox("unset", "", true, nil),
			idleSandbox("asleep", agentsv1beta1.SandboxOperatingModeSuspended, true, nil),
			idleSandbox("pending", agentsv1beta1.SandboxOperatingModeRunning, true, nil),
			idleSandbox("gone", agentsv1beta1.SandboxOperatingModeRunning, true, nil, "10.0.0.9"),
			idleSandbox("plain", agentsv1beta1.SandboxOperatingModeRunning, false, nil),
			idleSandbox("remote", agentsv1beta1.SandboxOperatingModeRunning, true, map[string]string{workspace.RemoteControlAnnotation: "claude,codex", idle.RemoteControlStatusAnnotation: "claude=connected", idle.InUseAnnotation: "ssh"}),
		},
		pod("dev", "uid-dev", corev1.PodRunning, "10.0.0.7"),
		pod("unset", "uid-unset", corev1.PodRunning, "fd00::8"),
		pod("pending", "uid-pending", corev1.PodPending, ""),
		deleting,
		pod("stray", "", corev1.PodRunning, "10.0.0.10"),
		pod("plain", "uid-plain", corev1.PodRunning, "10.0.0.11"),
		pod("remote", "uid-remote", corev1.PodRunning, "10.0.0.12"),
	)
	got, err := fleet.Workspaces(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]idle.Workspace{
		"dev":     {Name: "dev", Running: true, PodIP: netip.MustParseAddr("10.0.0.7"), Timeout: "20s"},
		"unset":   {Name: "unset", Running: true, PodIP: netip.MustParseAddr("fd00::8")},
		"asleep":  {Name: "asleep"},
		"pending": {Name: "pending", Running: true},
		"gone":    {Name: "gone", Running: true},
		"remote":  {Name: "remote", Running: true, PodIP: netip.MustParseAddr("10.0.0.12"), RemoteControl: []string{"claude", "codex"}, RemoteControlStatus: "claude=connected", InUse: "ssh"},
	}
	gotByName := map[string]idle.Workspace{}
	for _, w := range got {
		gotByName[w.Name] = w
	}
	if !reflect.DeepEqual(gotByName, want) {
		t.Fatalf("Workspaces =\n%+v\nwant\n%+v", gotByName, want)
	}
}

func TestIdleFleetSuspendSetsOperatingMode(t *testing.T) {
	fleet, cs := newIdleFleet(t, []*agentsv1beta1.Sandbox{idleSandbox("dev", agentsv1beta1.SandboxOperatingModeRunning, true, nil)})
	if err := fleet.Suspend(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Fatalf("operatingMode = %q, want Suspended", sb.Spec.OperatingMode)
	}
}

func TestIdleFleetSetsAndRemovesAnnotations(t *testing.T) {
	fleet, cs := newIdleFleet(t, []*agentsv1beta1.Sandbox{idleSandbox("dev", agentsv1beta1.SandboxOperatingModeRunning, true, map[string]string{idle.TimeoutAnnotation: "1h"})})
	status := func() (string, bool) {
		sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if sb.Annotations[idle.TimeoutAnnotation] != "1h" {
			t.Fatalf("the patch changed another annotation: %v", sb.Annotations)
		}
		v, ok := sb.Annotations[idle.RemoteControlStatusAnnotation]
		return v, ok
	}
	if err := fleet.Annotate(context.Background(), "dev", map[string]string{idle.RemoteControlStatusAnnotation: "claude=connected", idle.InUseAnnotation: "ssh"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := status(); v != "claude=connected" {
		t.Fatalf("status = %q, want claude=connected", v)
	}
	if err := fleet.Annotate(context.Background(), "dev", map[string]string{idle.RemoteControlStatusAnnotation: ""}); err != nil {
		t.Fatal(err)
	}
	if v, ok := status(); ok {
		t.Fatalf("status = %q, want it removed", v)
	}
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Annotations[idle.InUseAnnotation] != "ssh" {
		t.Fatalf("removing one annotation changed another: %v", sb.Annotations)
	}
}
