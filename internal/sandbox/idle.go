package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"
	sandboxclient "sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/typed/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// IdleFleet lists the workspaces in a namespace for the idler, and suspends them.
type IdleFleet struct {
	sandboxes sandboxclient.SandboxInterface
	pods      corev1client.PodInterface
}

func NewIdleFleet(clientset versioned.Interface, kube kubernetes.Interface, namespace string) *IdleFleet {
	return &IdleFleet{
		sandboxes: clientset.AgentsV1beta1().Sandboxes(namespace),
		pods:      kube.CoreV1().Pods(namespace),
	}
}

// Workspaces takes each pod IP from the running pod a Sandbox controls, not
// from the Sandbox's status, which can lag behind a pod that has been replaced.
func (f *IdleFleet) Workspaces(ctx context.Context) ([]idle.Workspace, error) {
	sandboxes, err := f.sandboxes.List(ctx, metav1.ListOptions{LabelSelector: workspace.Label + "=true"})
	if err != nil {
		return nil, fmt.Errorf("list sandboxes: %w", err)
	}
	pods, err := f.pods.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}
	podIPs := runningPodIPs(pods.Items)
	workspaces := make([]idle.Workspace, 0, len(sandboxes.Items))
	for _, sb := range sandboxes.Items {
		workspaces = append(workspaces, idle.Workspace{
			Name:                sb.Name,
			Running:             sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended,
			PodIP:               podIPs[sb.UID],
			Timeout:             sb.Annotations[idle.TimeoutAnnotation],
			RemoteControl:       control.RemoteControlOf(&sb),
			RemoteControlStatus: sb.Annotations[idle.RemoteControlStatusAnnotation],
			InUse:               sb.Annotations[idle.InUseAnnotation],
			Setup:               control.SetupOf(&sb).Prepares(),
			SetupStatus:         sb.Annotations[idle.SetupStatusAnnotation],
		})
	}
	return workspaces, nil
}

func (f *IdleFleet) Suspend(ctx context.Context, name string) error {
	_, err := setMode(ctx, f.sandboxes, name, agentsv1beta1.SandboxOperatingModeSuspended)
	return err
}

func (f *IdleFleet) Annotate(ctx context.Context, name string, annotations map[string]string) error {
	values := make(map[string]any, len(annotations))
	for k, v := range annotations {
		values[k] = v
		if v == "" {
			values[k] = nil
		}
	}
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": values}})
	if err != nil {
		return err
	}
	if _, err := f.sandboxes.Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("annotate sandbox %s: %w", name, err)
	}
	return nil
}

func runningPodIPs(pods []corev1.Pod) map[types.UID]netip.Addr {
	ips := make(map[types.UID]netip.Addr, len(pods))
	for _, pod := range pods {
		owner := metav1.GetControllerOf(&pod)
		if owner == nil || pod.Status.Phase != corev1.PodRunning || pod.DeletionTimestamp != nil {
			continue
		}
		if addr, err := netip.ParseAddr(pod.Status.PodIP); err == nil {
			ips[owner.UID] = addr
		}
	}
	return ips
}
