package sandbox_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"maps"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const namespace = "hatch"

var adaKey = func() ssh.PublicKey {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		panic(err)
	}
	return key
}()

var ada = workspace.Owner{Name: "ada", Exists: true, Keys: []ssh.PublicKey{adaKey}}

func newUser(name string, keys ...string) *unstructured.Unstructured {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&hatchv1alpha1.User{
		TypeMeta:   metav1.TypeMeta{APIVersion: hatchv1alpha1.GroupVersion.String(), Kind: "User"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: hatchv1alpha1.UserSpec{
			SSHKeys: keys,
			Quota: hatchv1alpha1.Quota{
				Workspaces: 2,
				CPU:        resource.MustParse("4"),
				Memory:     resource.MustParse("8Gi"),
				Storage:    resource.MustParse("50Gi"),
			},
		},
	})
	if err != nil {
		panic(err)
	}
	return &unstructured.Unstructured{Object: content}
}

func adaLine() string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(adaKey))) + " ada@laptop"
}

func newSandbox(mode agentsv1beta1.SandboxOperatingMode, ready *metav1.Condition, podIPs ...string) *agentsv1beta1.Sandbox {
	sb := &agentsv1beta1.Sandbox{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "dev",
			Namespace: namespace,
			Labels:    map[string]string{workspace.Label: "true", workspace.OwnerLabel: "ada"},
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
	users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"},
		newUser("ada", adaLine()),
		newUser("eve", "not a key", `from="10.0.0.0/8" `+adaLine()),
	)
	return sandbox.New(cs, users, namespace), cs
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
			workspace.Observation{Exists: true, Labeled: true, Owner: ada, Mode: workspace.Running, Ready: true, PodIP: netip.MustParseAddr("10.0.0.7")},
		},
		{
			"suspended workspace",
			newSandbox(agentsv1beta1.SandboxOperatingModeSuspended, readyCondition(metav1.ConditionFalse, agentsv1beta1.SandboxReasonSuspended)),
			workspace.Observation{Exists: true, Labeled: true, Owner: ada, Mode: workspace.Suspended},
		},
		{
			"expired workspace",
			newSandbox(agentsv1beta1.SandboxOperatingModeRunning, readyCondition(metav1.ConditionFalse, agentsv1beta1.SandboxReasonExpired)),
			workspace.Observation{Exists: true, Labeled: true, Owner: ada, Mode: workspace.Running, Expired: true},
		},
		{
			"unset operating mode means running",
			newSandbox("", nil),
			workspace.Observation{Exists: true, Labeled: true, Owner: ada, Mode: workspace.Running},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newClient(tt.sb)
			got, err := client.Observe(context.Background(), "dev")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Observe = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestObserveOwner(t *testing.T) {
	tests := []struct {
		name  string
		label string
		want  workspace.Owner
	}{
		{"owner label names a User", "ada", ada},
		{"missing owner label", "", workspace.Owner{}},
		{"owner label that is not a DNS label", "Ada/../x", workspace.Owner{}},
		{"owner label naming no User", "bob", workspace.Owner{Name: "bob"}},
		{"User whose keys are all malformed or carry options", "eve", workspace.Owner{Name: "eve", Exists: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sb := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil)
			sb.Labels[workspace.OwnerLabel] = tt.label
			if tt.label == "" {
				delete(sb.Labels, workspace.OwnerLabel)
			}
			client, _ := newClient(sb)
			got, err := client.Observe(context.Background(), "dev")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Owner, tt.want) {
				t.Fatalf("Owner = %+v, want %+v", got.Owner, tt.want)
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

func TestResumeLeavesAWorkspaceThatTheQuotaHasNoRoomForAsleep(t *testing.T) {
	sized := func(name string, mode agentsv1beta1.SandboxOperatingMode) *agentsv1beta1.Sandbox {
		sb := newSandbox(mode, nil)
		sb.Name = name
		sb.Spec.PodTemplate.Spec.Containers = []corev1.Container{{Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("3")}}}}
		return sb
	}
	client, cs := newClient(sized("dev", agentsv1beta1.SandboxOperatingModeSuspended), sized("busy", agentsv1beta1.SandboxOperatingModeRunning))
	if err := client.Resume(context.Background(), "dev"); !errors.Is(err, control.ErrQuota) {
		t.Fatalf("Resume = %v, want ErrQuota", err)
	}
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Fatalf("operatingMode = %q, want Suspended", sb.Spec.OperatingMode)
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

func TestGrantsNameTheCallerOfAKeyAndTheOwnerOfEachWorkspace(t *testing.T) {
	devKey := hatchtest.PublicKey(t)
	dev := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil)
	dev.Annotations = map[string]string{workspace.MCPKeyAnnotation: workspace.HostKeyLine(devKey)}
	unlabeled := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil)
	unlabeled.Name, unlabeled.Labels = "plain", map[string]string{workspace.OwnerLabel: "ada"}
	plainKey := hatchtest.PublicKey(t)
	unlabeled.Annotations = map[string]string{workspace.MCPKeyAnnotation: workspace.HostKeyLine(plainKey)}
	c, _ := newClient(dev, unlabeled)
	g, err := c.Grants(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := g.Caller(adaKey); err != nil || got != (workspace.Caller{User: "ada"}) {
		t.Fatalf("Caller(ada's key) = %+v, %v; want ada, not eve whose copy carries options", got, err)
	}
	if got, err := g.Caller(devKey); err != nil || got != (workspace.Caller{User: "ada", Workspace: "dev"}) {
		t.Fatalf("Caller(dev's MCP key) = %+v, %v; want ada from dev", got, err)
	}
	for name, key := range map[string]ssh.PublicKey{"an unknown key": hatchtest.PublicKey(t), "a Sandbox without the workspace label": plainKey} {
		if _, err := g.Caller(key); !errors.Is(err, workspace.ErrKeyNotAuthorized) {
			t.Fatalf("Caller(%s) error = %v, want ErrKeyNotAuthorized", name, err)
		}
	}
	if want := map[workspace.Name]workspace.Name{"dev": "ada"}; !maps.Equal(g.Workspaces, want) {
		t.Fatalf("Workspaces = %v, want %v: only labeled Sandboxes are workspaces", g.Workspaces, want)
	}
}
