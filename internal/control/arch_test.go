package control_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

func TestParseArch(t *testing.T) {
	for _, s := range []string{"", "amd64", "arm64"} {
		if got, err := control.ParseArch(s); err != nil || string(got) != s {
			t.Errorf("ParseArch(%q) = %q, %v; want it back", s, got, err)
		}
	}
	for _, s := range []string{"x86_64", "AMD64", "arm", "riscv64", "amd64 "} {
		_, err := control.ParseArch(s)
		if !errors.Is(err, control.ErrUnknownArch) || !strings.Contains(err.Error(), "amd64 or arm64") {
			t.Errorf("ParseArch(%q) = %v, want ErrUnknownArch naming amd64 or arm64", s, err)
		}
	}
}

func TestAnArchPinsTheWorkspacePodToNodesOfThatArch(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Arch: "arm64"}})
	if got := sb.Spec.PodTemplate.Spec.NodeSelector[corev1.LabelArchStable]; got != "arm64" {
		t.Fatalf("nodeSelector = %v, want kubernetes.io/arch=arm64", sb.Spec.PodTemplate.Spec.NodeSelector)
	}
	if control.ArchOf(sb) != control.ARM64 || c.View(sb).Arch != "arm64" {
		t.Fatalf("ArchOf = %q, view arch = %q; want arm64", control.ArchOf(sb), c.View(sb).Arch)
	}
	if c.Template.Spec.PodTemplate.Spec.NodeSelector != nil {
		t.Fatal("rendering pinned the chart's template too")
	}

	anywhere := create(t, c, control.CreateInput{Name: "any"})
	if _, ok := anywhere.Spec.PodTemplate.Spec.NodeSelector[corev1.LabelArchStable]; ok || c.View(anywhere).Arch != "" {
		t.Fatalf("a workspace without arch got nodeSelector %v", anywhere.Spec.PodTemplate.Spec.NodeSelector)
	}
}

func TestACreateWithAnUnknownArchIsRefused(t *testing.T) {
	if _, err := newConfig(t).ParseCreate("ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Arch: "x86_64"}}); !errors.Is(err, control.ErrUnknownArch) {
		t.Fatalf("ParseCreate = %v, want ErrUnknownArch", err)
	}
}

func node(name, arch string, edit ...func(*corev1.Node)) corev1.Node {
	n := corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{corev1.LabelArchStable: arch}},
		Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}},
	}
	for _, e := range edit {
		e(&n)
	}
	return n
}

func TestAvailableListsOnlyArchesWithANodeThatCanTakeAWorkspace(t *testing.T) {
	cordoned := func(n *corev1.Node) { n.Spec.Unschedulable = true }
	notReady := func(n *corev1.Node) { n.Status.Conditions[0].Status = corev1.ConditionFalse }
	tainted := func(effect corev1.TaintEffect) func(*corev1.Node) {
		return func(n *corev1.Node) {
			n.Spec.Taints = []corev1.Taint{{Key: "node-role.kubernetes.io/control-plane", Effect: effect}}
		}
	}
	c := newConfig(t)
	for _, tc := range []struct {
		name  string
		nodes []corev1.Node
		want  []control.Arch
	}{
		{"no nodes", nil, []control.Arch{}},
		{"amd64 only", []corev1.Node{node("a", "amd64"), node("b", "amd64")}, []control.Arch{control.AMD64}},
		{"both, in a fixed order", []corev1.Node{node("a", "arm64"), node("b", "amd64")}, []control.Arch{control.AMD64, control.ARM64}},
		{"an arch hatch has no images for", []corev1.Node{node("a", "riscv64")}, []control.Arch{}},
		{"a cordoned arm64 node", []corev1.Node{node("a", "amd64"), node("b", "arm64", cordoned)}, []control.Arch{control.AMD64}},
		{"an arm64 node that isn't ready", []corev1.Node{node("a", "amd64"), node("b", "arm64", notReady)}, []control.Arch{control.AMD64}},
		{"an arm64 node tainted NoSchedule", []corev1.Node{node("a", "amd64"), node("b", "arm64", tainted(corev1.TaintEffectNoSchedule))}, []control.Arch{control.AMD64}},
		{"an arm64 node tainted only PreferNoSchedule", []corev1.Node{node("b", "arm64", tainted(corev1.TaintEffectPreferNoSchedule))}, []control.Arch{control.ARM64}},
	} {
		if got := c.Available(tc.nodes); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Available = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAvailableHonorsTheTemplatesTolerationsAndNodeSelector(t *testing.T) {
	c := newConfig(t)
	pod := &c.Template.Spec.PodTemplate.Spec
	pod.Tolerations = []corev1.Toleration{{Key: "hatch", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}}
	pod.NodeSelector = map[string]string{"pool": "workspaces"}
	inPool := func(n *corev1.Node) { n.Labels["pool"] = "workspaces" }
	taintedForHatch := func(n *corev1.Node) {
		n.Spec.Taints = []corev1.Taint{{Key: "hatch", Value: "true", Effect: corev1.TaintEffectNoSchedule}}
	}
	got := c.Available([]corev1.Node{node("a", "amd64"), node("b", "arm64", inPool, taintedForHatch)})
	if !slices.Equal(got, []control.Arch{control.ARM64}) {
		t.Fatalf("Available = %v, want only arm64: amd64's node is outside the template's pool", got)
	}
}

func TestPlaceableRefusesAnArchNoNodeHasAndNamesTheOthers(t *testing.T) {
	if err := control.Placeable("", nil); err != nil {
		t.Fatalf("an unpinned workspace was refused: %v", err)
	}
	if err := control.Placeable(control.AMD64, []control.Arch{control.AMD64}); err != nil {
		t.Fatalf("amd64 with an amd64 node was refused: %v", err)
	}
	err := control.Placeable(control.ARM64, []control.Arch{control.AMD64})
	if !errors.Is(err, control.ErrArchUnavailable) || !strings.Contains(err.Error(), "pick amd64") {
		t.Fatalf("Placeable(arm64, [amd64]) = %v, want ErrArchUnavailable naming amd64", err)
	}
	if err := control.Placeable(control.ARM64, nil); !errors.Is(err, control.ErrArchUnavailable) {
		t.Fatalf("Placeable(arm64, none) = %v, want ErrArchUnavailable", err)
	}
}
