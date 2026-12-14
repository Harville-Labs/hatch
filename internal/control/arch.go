package control

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

// Arch is a CPU architecture a workspace can be pinned to, named as nodes
// label it in kubernetes.io/arch. The empty Arch runs on any node.
type Arch string

const (
	AMD64 Arch = "amd64"
	ARM64 Arch = "arm64"
)

// Arches are the architectures every hatch image is built for.
var Arches = []Arch{AMD64, ARM64}

var (
	ErrUnknownArch     = errors.New("unknown arch")
	ErrArchUnavailable = errors.New("no node that can run workspaces has that architecture")
)

func ParseArch(s string) (Arch, error) {
	if s == "" || slices.Contains(Arches, Arch(s)) {
		return Arch(s), nil
	}
	return "", fmt.Errorf("%q: %w; use %s, or leave it empty to run on any node", s, ErrUnknownArch, archList(Arches))
}

// ArchOf is the architecture sb's pod is pinned to, or empty when it may run
// on any node.
func ArchOf(sb *agentsv1beta1.Sandbox) Arch {
	return Arch(sb.Spec.PodTemplate.Spec.NodeSelector[corev1.LabelArchStable])
}

func withArch(pod *corev1.PodSpec, arch Arch) {
	if arch == "" {
		return
	}
	selector := make(map[string]string, len(pod.NodeSelector)+1)
	for k, v := range pod.NodeSelector {
		selector[k] = v
	}
	selector[corev1.LabelArchStable] = string(arch)
	pod.NodeSelector = selector
}

// Available lists the architectures of Arches with a node that could take a
// workspace pod: schedulable, ready, carrying the template's other node
// selector labels and with every NoSchedule or NoExecute taint tolerated.
func (c Config) Available(nodes []corev1.Node) []Arch {
	pod := c.Template.Spec.PodTemplate.Spec
	var found []Arch
	for i := range nodes {
		arch := Arch(nodes[i].Labels[corev1.LabelArchStable])
		if slices.Contains(Arches, arch) && !slices.Contains(found, arch) && takes(&nodes[i], pod) {
			found = append(found, arch)
		}
	}
	return slices.DeleteFunc(slices.Clone(Arches), func(a Arch) bool { return !slices.Contains(found, a) })
}

// Placeable refuses an architecture no node in available has.
func Placeable(arch Arch, available []Arch) error {
	if arch == "" || slices.Contains(available, arch) {
		return nil
	}
	if len(available) == 0 {
		return fmt.Errorf("%s: %w, and no node is ready to run any", arch, ErrArchUnavailable)
	}
	return fmt.Errorf("%s: %w; pick %s, or leave arch empty", arch, ErrArchUnavailable, archList(available))
}

func takes(node *corev1.Node, pod corev1.PodSpec) bool {
	if node.Spec.Unschedulable || !ready(node) {
		return false
	}
	for k, v := range pod.NodeSelector {
		if k != corev1.LabelArchStable && node.Labels[k] != v {
			return false
		}
	}
	for i := range node.Spec.Taints {
		taint := &node.Spec.Taints[i]
		if taint.Effect == corev1.TaintEffectPreferNoSchedule {
			continue
		}
		if !slices.ContainsFunc(pod.Tolerations, func(t corev1.Toleration) bool { return t.ToleratesTaint(logr.Discard(), taint, false) }) {
			return false
		}
	}
	return true
}

func ready(node *corev1.Node) bool {
	return slices.ContainsFunc(node.Status.Conditions, func(c corev1.NodeCondition) bool {
		return c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue
	})
}

func archList(arches []Arch) string {
	names := make([]string, len(arches))
	for i, a := range arches {
		names[i] = string(a)
	}
	return strings.Join(names, " or ")
}
