package control

import (
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
)

var ErrQuota = errors.New("over quota")

// Resources is what one workspace counts against its owner's quota.
type Resources struct {
	CPU     resource.Quantity
	Memory  resource.Quantity
	Storage resource.Quantity
}

// ResourcesOf sums each container's limit (its request when it sets no limit)
// and the requested size of every volume claim template.
func ResourcesOf(b agentsv1beta1.SandboxBlueprint) Resources {
	limits := containerTotal(b, limitOrRequest)
	r := Resources{CPU: limits.CPU, Memory: limits.Memory}
	for _, v := range b.VolumeClaimTemplates {
		r.Storage.Add(v.Spec.Resources.Requests[corev1.ResourceStorage])
	}
	return r
}

func containerTotal(b agentsv1beta1.SandboxBlueprint, pick func(corev1.ResourceRequirements, corev1.ResourceName) resource.Quantity) Compute {
	var total Compute
	for _, c := range b.PodTemplate.Spec.Containers {
		total.CPU.Add(pick(c.Resources, corev1.ResourceCPU))
		total.Memory.Add(pick(c.Resources, corev1.ResourceMemory))
	}
	return total
}

func request(r corev1.ResourceRequirements, name corev1.ResourceName) resource.Quantity {
	return r.Requests[name]
}

func limitOrRequest(r corev1.ResourceRequirements, name corev1.ResourceName) resource.Quantity {
	if q, ok := r.Limits[name]; ok {
		return q
	}
	return r.Requests[name]
}

// Admit refuses a change from the owner's workspaces before to after when any
// total it raises ends above the quota. A change that raises nothing is always
// admitted, so lowering a quota never blocks shrinking or restarting.
func Admit(q hatchv1alpha1.Quota, before, after []Resources) error {
	var errs []error
	if n, was := len(after), len(before); n > was && n > int(q.Workspaces) {
		errs = append(errs, fmt.Errorf("%w: %d workspaces would exceed the quota of %d", ErrQuota, n, q.Workspaces))
	}
	check := func(name string, quota resource.Quantity, get func(Resources) resource.Quantity) {
		was, now := total(before, get), total(after, get)
		if now.Cmp(was) > 0 && now.Cmp(quota) > 0 {
			errs = append(errs, fmt.Errorf("%w: %s would total %s, above the quota of %s", ErrQuota, name, now.String(), quota.String()))
		}
	}
	check("cpu", q.CPU, func(r Resources) resource.Quantity { return r.CPU })
	check("memory", q.Memory, func(r Resources) resource.Quantity { return r.Memory })
	check("storage", q.Storage, func(r Resources) resource.Quantity { return r.Storage })
	return errors.Join(errs...)
}

func total(rs []Resources, get func(Resources) resource.Quantity) resource.Quantity {
	var sum resource.Quantity
	for _, r := range rs {
		sum.Add(get(r))
	}
	return sum
}
