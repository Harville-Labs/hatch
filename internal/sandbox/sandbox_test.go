package sandbox_test

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const namespace = "hatch"

func newSandbox(mode agentsv1beta1.SandboxOperatingMode, ready *metav1.Condition, podIPs ...string) *agentsv1beta1.Sandbox {
	sb := &agentsv1beta1.Sandbox{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "dev",
			Namespace:   namespace,
			Labels:      map[string]string{workspace.Label: "true"},
			Annotations: map[string]string{workspace.AuthorizedKeysAnnotation: "ssh-ed25519 AAAA dev"},
		},
		Spec:   agentsv1beta1.SandboxSpec{OperatingMode: mode},
		Status: agentsv1beta1.SandboxStatus{PodIPs: podIPs},
	}
	if ready != nil {
		sb.Status.Conditions = []metav1.Condition{*ready}
	}
	return sb
}

func readyCondition(status metav1.ConditionStatus, reason string) *metav1.Condition {
	return &metav1.Condition{Type: string(agentsv1beta1.SandboxConditionReady), Status: status, Reason: reason}
}

func newClient(objects ...*agentsv1beta1.Sandbox) (*sandbox.Client, *fake.Clientset) {
	cs := fake.NewSimpleClientset()
	gvr := agentsv1beta1.GroupVersion.WithResource("sandboxes")
	for _, o := range objects {
		if err := cs.Tracker().Create(gvr, o, namespace); err != nil {
			panic(err)
		}
	}
	return sandbox.New(cs, namespace), cs
}

func TestObserve(t *testing.T) {
	tests := []struct {
		name string
		sb   *agentsv1beta1.Sandbox
		want workspace.Observation
	}{
		{
			"ready running workspace",
			newSandbox(agentsv1beta1.SandboxOperatingModeRunning, readyCondition(metav1.ConditionTrue, "DependenciesReady"), "10.0.0.7", "fd00::7"),
			workspace.Observation{Exists: true, Labeled: true, AuthorizedKeys: "ssh-ed25519 AAAA dev", Mode: workspace.Running, Ready: true, PodIP: netip.MustParseAddr("10.0.0.7")},
		},
		{
			"suspended workspace",
			newSandbox(agentsv1beta1.SandboxOperatingModeSuspended, readyCondition(metav1.ConditionFalse, agentsv1beta1.SandboxReasonSuspended)),
			workspace.Observation{Exists: true, Labeled: true, AuthorizedKeys: "ssh-ed25519 AAAA dev", Mode: workspace.Suspended},
		},
		{
			"expired workspace",
			newSandbox(agentsv1beta1.SandboxOperatingModeRunning, readyCondition(metav1.ConditionFalse, agentsv1beta1.SandboxReasonExpired)),
			workspace.Observation{Exists: true, Labeled: true, AuthorizedKeys: "ssh-ed25519 AAAA dev", Mode: workspace.Running, Expired: true},
		},
		{
			"unset operating mode means running",
			newSandbox("", nil),
			workspace.Observation{Exists: true, Labeled: true, AuthorizedKeys: "ssh-ed25519 AAAA dev", Mode: workspace.Running},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newClient(tt.sb)
			got, err := client.Observe(context.Background(), "dev")
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("Observe = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestObserveUnlabeledSandbox(t *testing.T) {
	sb := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil)
	sb.Labels = map[string]string{workspace.Label: "false"}
	client, _ := newClient(sb)
	got, err := client.Observe(context.Background(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Exists || got.Labeled {
		t.Fatalf("Observe = %+v, want an existing, unlabeled sandbox", got)
	}
}

func TestObserveMissingSandbox(t *testing.T) {
	client, _ := newClient()
	got, err := client.Observe(context.Background(), "dev")
	if err != nil || got.Exists {
		t.Fatalf("Observe = %+v, %v; want a non-existent workspace and no error", got, err)
	}
}

func TestResumeSetsOperatingModeRunning(t *testing.T) {
	client, cs := newClient(newSandbox(agentsv1beta1.SandboxOperatingModeSuspended, nil))
	if err := client.Resume(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning {
		t.Fatalf("operatingMode = %q, want Running", sb.Spec.OperatingMode)
	}
	if sb.Labels[workspace.Label] != "true" {
		t.Fatal("Resume dropped the workspace label")
	}
}

func ready(o workspace.Observation) bool { return o.Ready }

func awaitAfterFirstLook(t *testing.T, client *sandbox.Client, done func(workspace.Observation) bool, change func()) (workspace.Observation, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	looked := make(chan struct{})
	var once sync.Once
	go func() {
		<-looked
		change()
	}()
	return client.Await(ctx, "dev", func(o workspace.Observation) bool {
		once.Do(func() { close(looked) })
		return done(o)
	})
}

func TestAwaitReturnsOnceSandboxBecomesReady(t *testing.T) {
	client, cs := newClient(newSandbox(agentsv1beta1.SandboxOperatingModeRunning, readyCondition(metav1.ConditionFalse, "DependenciesNotReady")))

	got, err := awaitAfterFirstLook(t, client, ready, func() {
		up := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, readyCondition(metav1.ConditionTrue, "DependenciesReady"), "10.0.0.9")
		if _, err := cs.AgentsV1beta1().Sandboxes(namespace).Update(context.Background(), up, metav1.UpdateOptions{}); err != nil {
			t.Error(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ready || got.PodIP != netip.MustParseAddr("10.0.0.9") {
		t.Fatalf("Await = %+v, want ready at 10.0.0.9", got)
	}
}

func TestAwaitReportsDeletedSandbox(t *testing.T) {
	client, cs := newClient(newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil))

	got, err := awaitAfterFirstLook(t, client, func(o workspace.Observation) bool { return !o.Exists }, func() {
		if err := cs.AgentsV1beta1().Sandboxes(namespace).Delete(context.Background(), "dev", metav1.DeleteOptions{}); err != nil {
			t.Error(err)
		}
	})
	if err != nil || got.Exists {
		t.Fatalf("Await = %+v, %v; want a deleted workspace", got, err)
	}
}

func TestAwaitMissingSandboxSettlesImmediately(t *testing.T) {
	client, _ := newClient()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	got, err := client.Await(ctx, "dev", func(o workspace.Observation) bool { return !o.Exists })
	if err != nil || got.Exists {
		t.Fatalf("Await = %+v, %v; want a missing workspace", got, err)
	}
}

func TestAwaitStopsAtDeadline(t *testing.T) {
	client, _ := newClient(newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := client.Await(ctx, "dev", ready)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
}
