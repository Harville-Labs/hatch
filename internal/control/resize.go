package control

import (
	"errors"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

// Change is what update_workspace did to a running workspace's pod.
type Change string

const (
	Resized   Change = "resized"
	Restarted Change = "restarted"
)

var (
	ErrNotOnlyCompute = errors.New("the change touches more than the workspace container's CPU and memory")
	ErrMemoryShrinks  = errors.New("a lower memory limit takes a restart: a running container can't be made to give memory back")
	ErrVMShrinks      = errors.New("a lower CPU or memory limit takes a restart: Kata adds CPUs and memory to a running VM but doesn't take them away")
	ErrVMNotAMD64     = errors.New("a VM resizes live only on an amd64 node: Kata on arm64 sizes the VM once, at boot")
	ErrVMFixedSize    = errors.New("this GPU runtime class sizes its VM once, at boot")
)

// resizable are the resources Kubernetes changes in a running container.
var resizable = []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory}

// LiveResize returns the workspace container's new resources when the running
// pod of prev, on a node of arch node, can take next by an in-place resize,
// and the reason it must restart instead. Under the cluster's VM runtime class
// (Kata on Cloud Hypervisor) only growth on amd64 resizes live.
func (c Config) LiveResize(prev, next *agentsv1beta1.Sandbox, node Arch) (corev1.ResourceRequirements, error) {
	before, after := workspaceOf(&prev.Spec.PodTemplate.Spec), workspaceOf(&next.Spec.PodTemplate.Spec)
	if before == nil || after == nil || !onlyComputeDiffers(prev.Spec.PodTemplate, next.Spec.PodTemplate, before.Resources) {
		return corev1.ResourceRequirements{}, ErrNotOnlyCompute
	}
	lower := func(name corev1.ResourceName) bool {
		was, now := before.Resources.Limits[name], after.Resources.Limits[name]
		return now.Cmp(was) < 0
	}
	if lower(corev1.ResourceMemory) {
		return corev1.ResourceRequirements{}, ErrMemoryShrinks
	}
	if class := runtimeClassName(&next.Spec.PodTemplate.Spec); c.VM(class) {
		switch {
		case class != c.RuntimeClassName:
			return corev1.ResourceRequirements{}, ErrVMFixedSize
		case node != AMD64:
			return corev1.ResourceRequirements{}, ErrVMNotAMD64
		case lower(corev1.ResourceCPU):
			return corev1.ResourceRequirements{}, ErrVMShrinks
		}
	}
	return after.Resources, nil
}

// onlyComputeDiffers reports whether next is prev with nothing changed but
// the workspace container's CPU and memory, whose resources in prev are was.
func onlyComputeDiffers(prev, next agentsv1beta1.PodTemplate, was corev1.ResourceRequirements) bool {
	next = *next.DeepCopy()
	ct := workspaceOf(&next.Spec)
	for _, name := range resizable {
		ct.Resources.Requests = withResourceOf(ct.Resources.Requests, was.Requests, name)
		ct.Resources.Limits = withResourceOf(ct.Resources.Limits, was.Limits, name)
	}
	return equality.Semantic.DeepEqual(prev, next)
}

func withResourceOf(l, from corev1.ResourceList, name corev1.ResourceName) corev1.ResourceList {
	q, ok := from[name]
	if !ok {
		delete(l, name)
		return l
	}
	return withQuantity(l, name, q)
}

func workspaceOf(pod *corev1.PodSpec) *corev1.Container {
	for i := range pod.Containers {
		if pod.Containers[i].Name == Container {
			return &pod.Containers[i]
		}
	}
	return nil
}

func runtimeClassName(pod *corev1.PodSpec) string {
	if pod.RuntimeClassName == nil {
		return ""
	}
	return *pod.RuntimeClassName
}
