package control

import (
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/idle"
)

var ErrQuota = errors.New("over quota")

// Resources is what one workspace counts against its owner's quota.
type Resources struct {
	CPU     resource.Quantity
	Memory  resource.Quantity
	Storage resource.Quantity
	GPU     int64
}

// ResourcesOf sums each container's limit (its request when it sets no limit)
// of cpu, memory and the GPU resource, and the requested size of every volume
// claim template.
func (c Config) ResourcesOf(b agentsv1beta1.SandboxBlueprint) Resources {
	limits := containerTotal(b, limitOrRequest)
	r := Resources{CPU: limits.CPU, Memory: limits.Memory}
	if c.GPU.Resource != "" {
		for _, ct := range b.PodTemplate.Spec.Containers {
			gpu := limitOrRequest(ct.Resources, c.GPU.Resource)
			r.GPU += gpu.Value()
		}
	}
	for _, v := range b.VolumeClaimTemplates {
		r.Storage.Add(v.Spec.Resources.Requests[corev1.ResourceStorage])
	}
	return r
}

// Held is what sb counts against its owner's quota now. A sleeping workspace
// holds only its volumes; one the idler is restarting counts as running.
func (c Config) Held(sb *agentsv1beta1.Sandbox) Resources {
	r := c.ResourcesOf(sb.Spec.SandboxBlueprint)
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended && sb.Annotations[idle.RestartingAnnotation] != idle.Yes {
		return Resources{Storage: r.Storage}
	}
	return r
}

// AdmitWake refuses to wake name when it and the workspaces of owned that run
// would exceed the quota.
func (c Config) AdmitWake(q hatchv1alpha1.Quota, owned []agentsv1beta1.Sandbox, name string) error {
	var before, after []Resources
	for i := range owned {
		held := c.Held(&owned[i])
		before = append(before, held)
		if owned[i].Name == name {
			held = c.ResourcesOf(owned[i].Spec.SandboxBlueprint)
		}
		after = append(after, held)
	}
	if err := Admit(q, before, after); err != nil {
		return fmt.Errorf("workspace %s can't wake: %w; sleep or delete another workspace first", name, err)
	}
	return nil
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

// Usage is what a set of workspaces counts against their owner's quota.
type Usage struct {
	Workspaces int
	Resources
}

func UsageOf(rs []Resources) Usage {
	u := Usage{Workspaces: len(rs)}
	for _, r := range rs {
		u.CPU.Add(r.CPU)
		u.Memory.Add(r.Memory)
		u.Storage.Add(r.Storage)
		u.GPU += r.GPU
	}
	return u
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
	was, now := UsageOf(before), UsageOf(after)
	var errs []error
	if now.Workspaces > was.Workspaces && now.Workspaces > int(q.Workspaces) {
		errs = append(errs, fmt.Errorf("%w: %d workspaces would exceed the quota of %d; delete_workspace frees one", ErrQuota, now.Workspaces, q.Workspaces))
	}
	if now.GPU > was.GPU && now.GPU > int64(q.GPU) {
		errs = append(errs, fmt.Errorf("%w: gpu would total %d, above the quota of %d", ErrQuota, now.GPU, q.GPU))
	}
	check := func(name string, quota, was, now resource.Quantity) {
		if now.Cmp(was) > 0 && now.Cmp(quota) > 0 {
			errs = append(errs, fmt.Errorf("%w: %s would total %s, above the quota of %s", ErrQuota, name, now.String(), quota.String()))
		}
	}
	check("cpu", q.CPU, was.CPU, now.CPU)
	check("memory", q.Memory, was.Memory, now.Memory)
	check("storage", q.Storage, was.Storage, now.Storage)
	return errors.Join(errs...)
}

// QuotaReport is what get_quota returns.
type QuotaReport struct {
	Quota         Totals       `json:"quota" jsonschema:"the most your workspaces may count, set by your administrator"`
	Used          Totals       `json:"used" jsonschema:"what your workspaces count now: the CPU, memory and GPU limits of those that are awake, and the volumes and number of all of them"`
	Sizes         []SizeOption `json:"sizes" jsonschema:"the sizes a workspace can have, with the CPU, memory and GPUs of each"`
	Architectures []Arch       `json:"architectures" jsonschema:"CPU architectures create_workspace's arch may name now: those with a node ready to run workspaces"`
}

type Totals struct {
	Workspaces int    `json:"workspaces"`
	CPU        string `json:"cpu"`
	Memory     string `json:"memory"`
	Storage    string `json:"storage"`
	GPU        int64  `json:"gpu"`
}

func Report(q hatchv1alpha1.Quota, used Usage) QuotaReport {
	return QuotaReport{
		Quota: Totals{Workspaces: int(q.Workspaces), CPU: q.CPU.String(), Memory: q.Memory.String(), Storage: q.Storage.String(), GPU: int64(q.GPU)},
		Used:  Totals{Workspaces: used.Workspaces, CPU: used.CPU.String(), Memory: used.Memory.String(), Storage: used.Storage.String(), GPU: used.GPU},
	}
}
