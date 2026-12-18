package control_test

import (
	"errors"
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
)

func sized(cpu, memory string) control.Size {
	c := control.Compute{CPU: resource.MustParse(cpu), Memory: resource.MustParse(memory)}
	return control.Size{Requests: c, Limits: c}
}

func resized(c control.Config, sb *agentsv1beta1.Sandbox, s control.Size) *agentsv1beta1.Sandbox {
	return c.Apply(sb, control.Update{Name: "dev", Size: &s}, now)
}

func TestLiveResizeKeepsThePodOnlyWhenTheRuntimeCanApplyTheChange(t *testing.T) {
	gpu := control.Size{Requests: sized("1", "2Gi").Requests, Limits: sized("1", "2Gi").Limits, GPU: 1, RuntimeClassName: "kata-qemu-nvidia-gpu"}
	biggerGPU := gpu
	biggerGPU.Limits = sized("2", "4Gi").Limits
	tests := []struct {
		name    string
		runtime string
		from    control.Size
		update  control.Update
		node    control.Arch
		want    error
	}{
		{"runc grows cpu and memory", "", sized("1", "2Gi"), control.Update{Size: ptr(sized("4", "8Gi"))}, control.ARM64, nil},
		{"runc lowers cpu", "", sized("4", "2Gi"), control.Update{Size: ptr(sized("1", "2Gi"))}, control.AMD64, nil},
		{"runc lowers memory", "", sized("1", "8Gi"), control.Update{Size: ptr(sized("1", "2Gi"))}, control.AMD64, control.ErrMemoryShrinks},
		{"kata grows on amd64", "kata", sized("1", "2Gi"), control.Update{Size: ptr(sized("4", "8Gi"))}, control.AMD64, nil},
		{"kata grows on arm64", "kata", sized("1", "2Gi"), control.Update{Size: ptr(sized("4", "8Gi"))}, control.ARM64, control.ErrVMNotAMD64},
		{"kata lowers cpu", "kata", sized("4", "2Gi"), control.Update{Size: ptr(sized("1", "2Gi"))}, control.AMD64, control.ErrVMShrinks},
		{"kata lowers memory", "kata", sized("1", "8Gi"), control.Update{Size: ptr(sized("1", "2Gi"))}, control.AMD64, control.ErrMemoryShrinks},
		{"a GPU VM grows", "kata", gpu, control.Update{Size: &biggerGPU}, control.AMD64, control.ErrVMFixedSize},
		{"a size that adds a GPU", "", sized("1", "2Gi"), control.Update{Size: &gpu}, control.AMD64, control.ErrNotOnlyCompute},
		{"a new image with a new size", "", sized("1", "2Gi"), control.Update{Image: "ghcr.io/harville-labs/hatch/workspace:next", Size: ptr(sized("4", "8Gi"))}, control.AMD64, control.ErrNotOnlyCompute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newConfig(t)
			c.RuntimeClassName = tt.runtime
			c.GPU = control.GPU{Resource: "nvidia.com/gpu", RuntimeClassNames: []string{"kata-qemu-nvidia-gpu"}}
			prev := resized(c, create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest"}), tt.from)
			tt.update.Name = "dev"
			next := c.Apply(prev, tt.update, now)

			got, err := c.LiveResize(prev, next, tt.node)
			if !errors.Is(err, tt.want) {
				t.Fatalf("LiveResize = %v, want %v", err, tt.want)
			}
			if err == nil && got.Limits.Memory().Cmp(tt.update.Size.Limits.Memory) != 0 {
				t.Fatalf("resources = %v, want the new size's", got)
			}
		})
	}
}
