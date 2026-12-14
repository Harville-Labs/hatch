package api_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func addNode(t *testing.T, h *harness, name, arch string) {
	t.Helper()
	n := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{corev1.LabelArchStable: arch}},
		Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}},
	}
	if _, err := h.kube.CoreV1().Nodes().Create(context.Background(), n, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestGetQuotaListsTheArchitecturesWithNodes(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	addNode(t, h, "amd", "amd64")
	if got := mustCall(t, ada, "get_quota", nil)["architectures"]; !slices.Equal(got.([]any), []any{"amd64"}) {
		t.Fatalf("get_quota architectures = %v, want [amd64]", got)
	}
	addNode(t, h, "arm", "arm64")
	if got := mustCall(t, ada, "get_quota", nil)["architectures"]; !slices.Equal(got.([]any), []any{"amd64", "arm64"}) {
		t.Fatalf("get_quota architectures = %v, want [amd64 arm64]", got)
	}
}

func TestACreatePinnedToAnArchWithoutNodesIsRefusedBeforeASandboxExists(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	addNode(t, h, "amd", "amd64")

	_, errText := call(t, ada, "create_workspace", map[string]any{"name": "arm", "image": image, "arch": "arm64"})
	if !strings.Contains(errText, "no node that can run workspaces has that architecture; pick amd64") {
		t.Fatalf("create_workspace on arm64 = %q, want a refusal naming amd64", errText)
	}
	if list, _ := h.sandbox.AgentsV1beta1().Sandboxes(namespace).List(context.Background(), metav1.ListOptions{}); len(list.Items) != 0 {
		t.Fatalf("a refused create left %d Sandboxes", len(list.Items))
	}
	if _, errText := call(t, ada, "create_workspace", map[string]any{"name": "odd", "image": image, "arch": "x86_64"}); !strings.Contains(errText, "use amd64 or arm64") {
		t.Fatalf("create_workspace with arch x86_64 = %q, want the allowed values", errText)
	}

	created := mustCall(t, ada, "create_workspace", map[string]any{"name": "amd", "image": image, "arch": "amd64"})
	if created["arch"] != "amd64" {
		t.Fatalf("create_workspace = %v, want arch amd64", created)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "amd", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := sb.Spec.PodTemplate.Spec.NodeSelector[corev1.LabelArchStable]; got != "amd64" {
		t.Fatalf("nodeSelector = %v, want kubernetes.io/arch=amd64", sb.Spec.PodTemplate.Spec.NodeSelector)
	}
	if got := mustCall(t, ada, "get_workspace", map[string]any{"name": "amd"}); got["arch"] != "amd64" {
		t.Fatalf("get_workspace = %v, want arch amd64", got)
	}
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "amd"})
	if got := mustCall(t, ada, "update_workspace", map[string]any{"name": "amd", "size": "small", "ttl": "1h"}); got["arch"] != "amd64" {
		t.Fatalf("update_workspace = %v, want it still pinned to amd64", got)
	}
	if _, errText := call(t, ada, "update_workspace", map[string]any{"name": "amd", "arch": "arm64"}); errText == "" {
		t.Fatal("update_workspace took an arch, which can't change")
	}
	if got := mustCall(t, ada, "create_workspace", map[string]any{"name": "any", "image": image, "disk": "1Gi"}); got["arch"] != nil {
		t.Fatalf("a create without arch answered arch %v, want none", got["arch"])
	}
}
