package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
)

var (
	ErrResizeInfeasible = errors.New("the node can't fit the new size")
	ErrResizeFailed     = errors.New("the node failed to resize the pod")
	ErrPodReplaced      = errors.New("the pod was replaced while it was resized")
	resizePollEvery     = 500 * time.Millisecond
)

// RunningPod returns the running pod sb controls and its node's CPU
// architecture, and ErrNoPod when no pod runs.
func (f *Fleet) RunningPod(ctx context.Context, sb *agentsv1beta1.Sandbox) (*corev1.Pod, control.Arch, error) {
	pod, err := f.newestPod(ctx, sb)
	if err != nil {
		return nil, "", err
	}
	if pod.Status.Phase != corev1.PodRunning || pod.DeletionTimestamp != nil {
		return nil, "", fmt.Errorf("workspace %s: %w", sb.Name, ErrNoPod)
	}
	node, err := f.nodes.Get(ctx, pod.Spec.NodeName, metav1.GetOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("get node %s of workspace %s: %w", pod.Spec.NodeName, sb.Name, err)
	}
	return pod, control.Arch(node.Labels[corev1.LabelArchStable]), nil
}

// Resize sets the CPU and memory of pod's container to those of r through the
// pod's resize subresource, and waits until the kubelet has applied them or
// reports it can't.
func (f *Fleet) Resize(ctx context.Context, pod *corev1.Pod, container string, r corev1.ResourceRequirements) error {
	patch, err := json.Marshal(map[string]any{"spec": map[string]any{"containers": []map[string]any{{
		"name":      container,
		"resources": map[string]any{"requests": compute(r.Requests), "limits": compute(r.Limits)},
	}}}})
	if err != nil {
		return err
	}
	patched, err := f.pods.Patch(ctx, pod.Name, types.StrategicMergePatchType, patch, metav1.PatchOptions{}, "resize")
	if err != nil {
		return fmt.Errorf("resize pod %s: %w", pod.Name, err)
	}
	err = wait.PollUntilContextCancel(ctx, resizePollEvery, true, func(ctx context.Context) (bool, error) {
		current, err := f.pods.Get(ctx, pod.Name, metav1.GetOptions{})
		if err != nil {
			return false, fmt.Errorf("get pod %s: %w", pod.Name, err)
		}
		if current.UID != pod.UID {
			return false, ErrPodReplaced
		}
		return resizeDone(current, patched.Generation, container)
	})
	if err != nil && ctx.Err() != nil {
		return fmt.Errorf("pod %s didn't finish resizing in time: %w", pod.Name, ctx.Err())
	}
	return err
}

func compute(l corev1.ResourceList) map[corev1.ResourceName]string {
	out := map[corev1.ResourceName]string{}
	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		if q, ok := l[name]; ok {
			out[name] = q.String()
		}
	}
	return out
}

// resizeDone reports whether the kubelet has seen the pod's spec of
// generation, finished resizing, and runs container with the spec's CPU and
// memory, and fails when the kubelet reports it can't resize the pod.
func resizeDone(pod *corev1.Pod, generation int64, container string) (bool, error) {
	for _, c := range pod.Status.Conditions {
		switch {
		case c.Type == corev1.PodResizePending && c.Reason == corev1.PodReasonInfeasible:
			return false, fmt.Errorf("%w: %s", ErrResizeInfeasible, c.Message)
		case c.Type == corev1.PodResizeInProgress && c.Reason == corev1.PodReasonError:
			return false, fmt.Errorf("%w: %s", ErrResizeFailed, c.Message)
		case c.Type == corev1.PodResizePending || c.Type == corev1.PodResizeInProgress:
			return false, nil
		}
	}
	if pod.Status.ObservedGeneration < generation {
		return false, nil
	}
	var want corev1.ResourceRequirements
	for _, ct := range pod.Spec.Containers {
		if ct.Name == container {
			want = ct.Resources
		}
	}
	for _, st := range pod.Status.ContainerStatuses {
		if st.Name == container {
			return st.Resources != nil && sameCompute(want.Limits, st.Resources.Limits) && sameCompute(want.Requests, st.Resources.Requests), nil
		}
	}
	return false, nil
}

func sameCompute(a, b corev1.ResourceList) bool {
	return a.Cpu().Cmp(*b.Cpu()) == 0 && a.Memory().Cmp(*b.Memory()) == 0
}
