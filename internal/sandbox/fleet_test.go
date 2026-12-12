package sandbox_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"
	extensionsfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"
	extensionsv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
)

var claimsResource = extensionsv1beta1.GroupVersion.WithResource("sandboxclaims")

func newClaimFleet(t *testing.T, bound string, patch func() error) (*sandbox.Fleet, *extensionsfake.Clientset) {
	t.Helper()
	sandboxes := fake.NewSimpleClientset()
	pooled := &agentsv1beta1.Sandbox{}
	pooled.Name, pooled.Namespace = "pool-abc", namespace
	if err := sandboxes.Tracker().Create(agentsv1beta1.GroupVersion.WithResource("sandboxes"), pooled, namespace); err != nil {
		t.Fatal(err)
	}
	if patch != nil {
		sandboxes.PrependReactor("patch", "sandboxes", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, patch()
		})
	}
	extensions := extensionsfake.NewSimpleClientset()
	extensions.PrependReactor("create", "sandboxclaims", func(action k8stesting.Action) (bool, runtime.Object, error) {
		claim := action.(k8stesting.CreateAction).GetObject().(*extensionsv1beta1.SandboxClaim)
		claim.Name = claim.GenerateName + "x1"
		return false, nil, nil
	})
	extensions.PrependReactor("get", "sandboxclaims", func(action k8stesting.Action) (bool, runtime.Object, error) {
		obj, err := extensions.Tracker().Get(claimsResource, namespace, action.(k8stesting.GetAction).GetName())
		if err != nil {
			return true, nil, err
		}
		claim := obj.(*extensionsv1beta1.SandboxClaim).DeepCopy()
		claim.Status.SandboxStatus.Name = bound
		return true, claim, nil
	})
	users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"})
	return sandbox.NewFleet(sandboxes, extensions, users, kubefake.NewClientset(), namespace), extensions
}

func TestPodIPReadsTheRunningPodTheSandboxControls(t *testing.T) {
	kube := kubefake.NewClientset()
	for _, p := range []*corev1.Pod{
		pod("dev", "uid-dev", corev1.PodRunning, "10.0.0.7"),
		pod("old", "uid-old", corev1.PodPending, "10.0.0.8"),
		pod("stray", "", corev1.PodRunning, "10.0.0.9"),
	} {
		if err := kube.Tracker().Add(p); err != nil {
			t.Fatal(err)
		}
	}
	users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"})
	fleet := sandbox.NewFleet(fake.NewSimpleClientset(), extensionsfake.NewSimpleClientset(), users, kube, namespace)
	running := &agentsv1beta1.Sandbox{}
	running.Name, running.UID = "dev", "uid-dev"
	if ip, err := fleet.PodIP(context.Background(), running); err != nil || ip != netip.MustParseAddr("10.0.0.7") {
		t.Fatalf("PodIP = %v, %v; want 10.0.0.7", ip, err)
	}
	pending := &agentsv1beta1.Sandbox{}
	pending.Name, pending.UID = "old", "uid-old"
	if _, err := fleet.PodIP(context.Background(), pending); !errors.Is(err, sandbox.ErrNoPod) {
		t.Fatalf("PodIP of a workspace whose pod isn't running = %v, want ErrNoPod", err)
	}
}

func claimsLeft(t *testing.T, extensions *extensionsfake.Clientset) int {
	t.Helper()
	list, err := extensions.Tracker().List(claimsResource, extensionsv1beta1.GroupVersion.WithKind("SandboxClaim"), namespace)
	if err != nil {
		t.Fatal(err)
	}
	return len(list.(*extensionsv1beta1.SandboxClaimList).Items)
}

func request() *extensionsv1beta1.SandboxClaim {
	return control.Claim("ada", control.Request{Pool: "fast", TTL: time.Hour}, time.Now())
}

func TestClaimLabelsTheBoundSandboxAsTheOwnersWorkspace(t *testing.T) {
	fleet, extensions := newClaimFleet(t, "pool-abc", nil)
	sb, err := fleet.Claim(context.Background(), request())
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if sb.Labels["hatch.harville.dev/owner"] != "ada" || sb.Labels["hatch.harville.dev/workspace"] != "true" {
		t.Fatalf("claimed sandbox labels = %v, want the workspace label and owner ada", sb.Labels)
	}
	if n := claimsLeft(t, extensions); n != 1 {
		t.Fatalf("%d claims left, want the 1 that holds the workspace", n)
	}
}

func TestClaimDeletesTheClaimWhenAdmissionRefusesTheLabel(t *testing.T) {
	refused := apierrors.NewForbidden(schema.GroupResource{Group: "agents.x-k8s.io", Resource: "sandboxes"}, "pool-abc",
		errors.New("ValidatingAdmissionPolicy 'hatch-workspace-sandboxes' denied request"))
	fleet, extensions := newClaimFleet(t, "pool-abc", func() error { return refused })
	if _, err := fleet.Claim(context.Background(), request()); !apierrors.IsForbidden(err) {
		t.Fatalf("Claim error = %v, want the admission refusal", err)
	}
	if n := claimsLeft(t, extensions); n != 0 {
		t.Fatalf("%d claims left after a refused label, want 0", n)
	}
}

func TestClaimDeletesTheClaimWhenTheCallerGoesAwayDuringTheLabel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fleet, extensions := newClaimFleet(t, "pool-abc", func() error {
		cancel()
		return context.Canceled
	})
	if _, err := fleet.Claim(ctx, request()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Claim error = %v, want context.Canceled", err)
	}
	if n := claimsLeft(t, extensions); n != 0 {
		t.Fatalf("%d claims left after the caller went away, want 0", n)
	}
}

func TestClaimDeletesAClaimThePoolNeverBinds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	fleet, extensions := newClaimFleet(t, "", nil)
	if _, err := fleet.Claim(ctx, request()); !errors.Is(err, sandbox.ErrUnclaimed) {
		t.Fatalf("Claim error = %v, want ErrUnclaimed", err)
	}
	if n := claimsLeft(t, extensions); n != 0 {
		t.Fatalf("%d claims left after an unbound claim timed out, want 0", n)
	}
}
