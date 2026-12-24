package sandbox_test

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubefake "k8s.io/client-go/kubernetes/fake"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/egress"
	"github.com/Harville-Labs/hatch/internal/egress/proxy"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestIdentifyNamesAWorkspaceOnlyWhenItsPodIsCertain(t *testing.T) {
	cs := fake.NewSimpleClientset()
	limited := idleSandbox("dev", agentsv1beta1.SandboxOperatingModeRunning, true, map[string]string{control.EgressAnnotation: "*.example.com,pypi.org"})
	limited.Labels[workspace.OwnerLabel] = "ada"
	for _, sb := range []*agentsv1beta1.Sandbox{limited, idleSandbox("open", agentsv1beta1.SandboxOperatingModeRunning, true, nil), idleSandbox("other", agentsv1beta1.SandboxOperatingModeRunning, false, nil)} {
		if err := cs.Tracker().Create(agentsv1beta1.GroupVersion.WithResource("sandboxes"), sb, namespace); err != nil {
			t.Fatal(err)
		}
	}
	labeled := func(p *corev1.Pod, change func(*corev1.Pod)) *corev1.Pod {
		p.Labels = map[string]string{workspace.Label: "true"}
		if change != nil {
			change(p)
		}
		return p
	}
	kube := kubefake.NewClientset(
		labeled(pod("dev", "uid-dev", corev1.PodRunning, "10.244.0.1"), nil),
		labeled(pod("open", "uid-open", corev1.PodRunning, "10.244.0.2"), nil),
		labeled(pod("other", "uid-other", corev1.PodRunning, "10.244.0.3"), nil),
		labeled(pod("job", "", corev1.PodRunning, "10.244.0.4"), nil),
		labeled(pod("done", "uid-dev", corev1.PodSucceeded, "10.244.0.5"), nil),
		labeled(pod("stopping", "uid-dev", corev1.PodRunning, "10.244.0.6"), func(p *corev1.Pod) { p.DeletionTimestamp, p.Finalizers = &metav1.Time{}, []string{"x"} }),
		labeled(pod("twin-a", "uid-dev", corev1.PodRunning, "10.244.0.7"), nil),
		labeled(pod("twin-b", "uid-dev", corev1.PodRunning, "10.244.0.7"), nil),
		labeled(pod("old", "uid-of-an-older-dev", corev1.PodRunning, "10.244.0.8"), func(p *corev1.Pod) { p.OwnerReferences[0].Name = "dev" }),
		pod("unlabeled", "uid-dev", corev1.PodRunning, "10.244.0.9"),
	)
	sources := sandbox.NewEgressSources(cs, kube, namespace)
	for addr, want := range map[string]egress.Workspace{
		"10.244.0.1": {Name: "dev", Owner: "ada", Limited: true, Allow: []string{"*.example.com", "pypi.org"}},
		"10.244.0.2": {Name: "open", Allow: []string{}},
	} {
		if got, err := sources.Identify(context.Background(), netip.MustParseAddr(addr)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Identify(%s) = %+v, %v; want %+v", addr, got, err, want)
		}
	}
	for _, addr := range []string{"10.244.0.3", "10.244.0.4", "10.244.0.5", "10.244.0.6", "10.244.0.7", "10.244.0.8", "10.244.0.99"} {
		if got, err := sources.Identify(context.Background(), netip.MustParseAddr(addr)); !errors.Is(err, proxy.ErrUnknown) {
			t.Errorf("Identify(%s) = %+v, %v; want ErrUnknown", addr, got, err)
		}
	}
}
