package sandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"
	extensionsfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/sandbox"
)

func compute(cpu, memory string) corev1.ResourceRequirements {
	l := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(memory)}
	return corev1.ResourceRequirements{Requests: l, Limits: l}
}

func TestResizeWaitsUntilTheKubeletRunsTheContainerAtTheNewSize(t *testing.T) {
	small, large := compute("1", "2Gi"), compute("4", "8Gi")
	tests := []struct {
		name       string
		running    corev1.ResourceRequirements
		conditions []corev1.PodCondition
		want       error
	}{
		{"the container runs at the new size", large, nil, nil},
		{"the container still runs at the old size", small, nil, context.DeadlineExceeded},
		{"the kubelet defers the resize", large, []corev1.PodCondition{{Type: corev1.PodResizePending, Reason: corev1.PodReasonDeferred}}, context.DeadlineExceeded},
		{"the kubelet is still resizing", large, []corev1.PodCondition{{Type: corev1.PodResizeInProgress}}, context.DeadlineExceeded},
		{"the node can't fit the new size", small, []corev1.PodCondition{{Type: corev1.PodResizePending, Reason: corev1.PodReasonInfeasible}}, sandbox.ErrResizeInfeasible},
		{"the runtime fails the resize", small, []corev1.PodCondition{{Type: corev1.PodResizeInProgress, Reason: corev1.PodReasonError}}, sandbox.ErrResizeFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: "dev", Namespace: namespace, UID: "pod-1"},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "workspace", Resources: small}}},
				Status: corev1.PodStatus{
					Phase:             corev1.PodRunning,
					Conditions:        tt.conditions,
					ContainerStatuses: []corev1.ContainerStatus{{Name: "workspace", Resources: &tt.running}},
				},
			}
			kube := kubefake.NewClientset(p)
			users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
				map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"})
			fleet := sandbox.NewFleet(fake.NewSimpleClientset(), extensionsfake.NewSimpleClientset(), users, kube, namespace)
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()

			err := fleet.Resize(ctx, p, "workspace", large)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Resize = %v, want %v", err, tt.want)
			}
			resized, getErr := kube.CoreV1().Pods(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
			if getErr != nil {
				t.Fatal(getErr)
			}
			if got := resized.Spec.Containers[0].Resources.Limits; got.Memory().String() != "8Gi" || got.Cpu().String() != "4" {
				t.Fatalf("pod limits = %v, want the new size patched in", got)
			}
		})
	}
}
