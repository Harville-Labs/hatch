package sandbox

import (
	"context"
	"errors"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

var ErrNoLog = errors.New("the container has no log yet")

// Logs reads one container's log from the newest pod the Sandbox controls.
func (f *Fleet) Logs(ctx context.Context, sb *agentsv1beta1.Sandbox, opts *corev1.PodLogOptions) ([]byte, error) {
	pod, err := f.newestPod(ctx, sb)
	if err != nil {
		return nil, err
	}
	raw, err := f.pods.GetLogs(pod.Name, opts).DoRaw(ctx)
	if apierrors.IsBadRequest(err) {
		return nil, fmt.Errorf("workspace %s, container %s: %w: %s", sb.Name, opts.Container, ErrNoLog, err.Error())
	}
	if err != nil {
		return nil, fmt.Errorf("read the %s log of workspace %s: %w", opts.Container, sb.Name, err)
	}
	return raw, nil
}

// newestPod returns the newest pod sb controls, and ErrNoPod when it has none.
func (f *Fleet) newestPod(ctx context.Context, sb *agentsv1beta1.Sandbox) (*corev1.Pod, error) {
	pods, err := f.pods.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}
	owned := slices.DeleteFunc(pods.Items, func(p corev1.Pod) bool {
		owner := metav1.GetControllerOf(&p)
		return owner == nil || owner.UID != sb.UID
	})
	if len(owned) == 0 {
		return nil, fmt.Errorf("workspace %s: %w", sb.Name, ErrNoPod)
	}
	pod := slices.MaxFunc(owned, func(a, b corev1.Pod) int { return a.CreationTimestamp.Compare(b.CreationTimestamp.Time) })
	return &pod, nil
}
