package sandbox

import (
	"context"
	"fmt"
	"net/netip"
	"slices"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/kubernetes"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"
	sandboxclient "sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/typed/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/egress"
	"github.com/Harville-Labs/hatch/internal/egress/proxy"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// EgressSources names the workspace a connection to the egress proxy comes
// from.
type EgressSources struct {
	sandboxes sandboxclient.SandboxInterface
	pods      corev1client.PodInterface
}

func NewEgressSources(clientset versioned.Interface, kube kubernetes.Interface, namespace string) *EgressSources {
	return &EgressSources{sandboxes: clientset.AgentsV1beta1().Sandboxes(namespace), pods: kube.CoreV1().Pods(namespace)}
}

// Identify finds the one running pod with addr and the workspace Sandbox that
// controls it. It answers proxy.ErrUnknown when there isn't exactly one.
func (e *EgressSources) Identify(ctx context.Context, addr netip.Addr) (egress.Workspace, error) {
	pods, err := e.pods.List(ctx, metav1.ListOptions{
		LabelSelector: workspace.Label + "=true",
		FieldSelector: fields.OneTermEqualSelector("status.podIP", addr.String()).String(),
	})
	if err != nil {
		return egress.Workspace{}, fmt.Errorf("list the pods at %s: %w", addr, err)
	}
	pods.Items = slices.DeleteFunc(pods.Items, func(p corev1.Pod) bool {
		return p.Status.PodIP != addr.String() || p.Status.Phase != corev1.PodRunning || p.DeletionTimestamp != nil || p.Spec.HostNetwork
	})
	if len(pods.Items) != 1 {
		return egress.Workspace{}, fmt.Errorf("%s: %w", addr, proxy.ErrUnknown)
	}
	owner := metav1.GetControllerOf(&pods.Items[0])
	if owner == nil || owner.Kind != "Sandbox" {
		return egress.Workspace{}, fmt.Errorf("%s: %w", addr, proxy.ErrUnknown)
	}
	sb, err := e.sandboxes.Get(ctx, owner.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) || err == nil && (sb.UID != owner.UID || sb.Labels[workspace.Label] != "true") {
		return egress.Workspace{}, fmt.Errorf("%s: %w", addr, proxy.ErrUnknown)
	}
	if err != nil {
		return egress.Workspace{}, fmt.Errorf("get sandbox %s: %w", owner.Name, err)
	}
	allow, limited := control.EgressOf(sb)
	return egress.Workspace{Name: sb.Name, Owner: sb.Labels[workspace.OwnerLabel], Limited: limited, Allow: allow}, nil
}
