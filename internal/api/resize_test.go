package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubefake "k8s.io/client-go/kubernetes/fake"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	"github.com/Harville-Labs/hatch/internal/control"
)

// runningPod gives the workspace dev a running pod on an amd64 node, and
// returns that pod's UID.
func runningPod(t *testing.T, cs *fake.Clientset, kube *kubefake.Clientset) string {
	t.Helper()
	ctx := context.Background()
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(ctx, "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a", Labels: map[string]string{corev1.LabelArchStable: "amd64"}}}
	if _, err := kube.CoreV1().Nodes().Create(ctx, node, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	controller := true
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "dev", Namespace: namespace, UID: "pod-1",
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "agents.x-k8s.io/v1beta1", Kind: "Sandbox", Name: "dev", UID: sb.UID, Controller: &controller}}},
		Spec:   *sb.Spec.PodTemplate.Spec.DeepCopy(),
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	pod.Spec.NodeName = node.Name
	if _, err := kube.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	return string(pod.UID)
}

// kubelet plays the kubelet for pod dev until the test ends: it applies each
// resize, or reports it infeasible.
func kubelet(t *testing.T, kube *kubefake.Clientset, infeasible bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	pods := kube.CoreV1().Pods(namespace)
	go func() {
		for ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
			pod, err := pods.Get(ctx, "dev", metav1.GetOptions{})
			if err != nil {
				continue
			}
			pod.Status.ContainerStatuses = nil
			pod.Status.Conditions = nil
			for _, ct := range pod.Spec.Containers {
				applied := ct.Resources
				pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, corev1.ContainerStatus{Name: ct.Name, Resources: &applied})
			}
			if infeasible {
				pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodResizePending, Status: corev1.ConditionTrue, Reason: corev1.PodReasonInfeasible, Message: "Node didn't have enough capacity: memory"}}
			}
			_, _ = pods.UpdateStatus(ctx, pod, metav1.UpdateOptions{})
		}
	}()
}

// stopOnSuspend reports the pod stopped as soon as the workspace is suspended,
// as the controller would, and sends whether it ever was.
func stopOnSuspend(cs *fake.Clientset) <-chan bool {
	sandboxes := cs.AgentsV1beta1().Sandboxes(namespace)
	suspended := make(chan bool, 1)
	go func() {
		deadline := time.Now().Add(1500 * time.Millisecond)
		for time.Now().Before(deadline) {
			sb, err := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
			if err == nil && sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
				sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionSuspended), Status: metav1.ConditionTrue, Reason: "PodTerminated", ObservedGeneration: sb.Generation}}
				_, _ = sandboxes.UpdateStatus(context.Background(), sb, metav1.UpdateOptions{})
				suspended <- true
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		suspended <- false
	}()
	return suspended
}

func TestANewSizeResizesARunningWorkspaceInPlaceWhenItCan(t *testing.T) {
	tests := []struct {
		name        string
		from, to    string
		infeasible  bool
		want        control.Change
		wantReason  string
		wantLimits  string
		wantSuspend bool
	}{
		{"a bigger size resizes the pod live", "small", "large", false, control.Resized, "", "8Gi", false},
		{"less memory restarts the pod", "large", "small", false, control.Restarted, "lower memory limit", "2Gi", true},
		{"a resize the node can't fit restarts the pod", "small", "large", true, control.Restarted, "Node didn't have enough capacity", "8Gi", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, cs, kube := newService(t, newUser("ada", 3, "8"))
			ctx := context.Background()
			if _, err := svc.Create(ctx, "ada", control.CreateInput{Name: "dev", Image: image, Size: tt.from}); err != nil {
				t.Fatal(err)
			}
			uid := runningPod(t, cs, kube)
			kubelet(t, kube, tt.infeasible)
			suspended := stopOnSuspend(cs)

			got, err := svc.Update(ctx, "ada", control.UpdateInput{Name: "dev", Size: tt.to})
			if err != nil {
				t.Fatal(err)
			}
			if got.Change != tt.want || !strings.Contains(got.RestartReason, tt.wantReason) || got.Limits.Memory != tt.wantLimits {
				t.Fatalf("update = change %q, reason %q, limits %+v; want %q, a reason with %q, memory %s", got.Change, got.RestartReason, got.Limits, tt.want, tt.wantReason, tt.wantLimits)
			}
			if <-suspended != tt.wantSuspend {
				t.Fatalf("the workspace was suspended: %v, want %v", !tt.wantSuspend, tt.wantSuspend)
			}
			if tt.want != control.Resized {
				return
			}
			pod, err := kube.CoreV1().Pods(namespace).Get(ctx, "dev", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			limits := pod.Spec.Containers[0].Resources.Limits
			if string(pod.UID) != uid || limits.Memory().String() != "8Gi" || limits.Cpu().String() != "4" {
				t.Fatalf("pod %s limits %v, want pod %s resized to 4 CPU and 8Gi", pod.UID, limits, uid)
			}
		})
	}
}
