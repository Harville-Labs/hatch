package control_test

import (
	"errors"
	"strings"
	"testing"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

const gpuSizes = `  large: {cpu: "4", memory: 8Gi}
  passthrough: {cpu: "4", memory: 8Gi, gpu: 1, runtimeClassName: kata-qemu-nvidia-gpu}
  shared: {cpu: "2", memory: 4Gi, gpu: 2, runtimeClassName: nvidia}
`

const gpuSettings = "gpu: {resource: nvidia.com/gpu, runtimeClassNames: [kata-qemu-nvidia-gpu], runcRuntimeClassNames: [nvidia]}\n"

func gpuSettingsWith(from, to string) string {
	s := strings.Replace(settings, `  large: {cpu: "4", memory: 8Gi}`+"\n", gpuSizes, 1) + gpuSettings
	return strings.Replace(s, from, to, 1)
}

func newGPUConfig(t *testing.T) control.Config {
	t.Helper()
	c, err := control.ParseConfig([]byte(gpuSettingsWith("", "")), chartTemplate(t), chartBuild(t))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAGPUSizeRequestsItsGPUsUnderItsRuntimeClass(t *testing.T) {
	c := newGPUConfig(t)
	sb := create(t, c, control.CreateInput{Name: "train", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "shared"}})
	ct := workspaceContainer(t, sb)
	if got, want := ct.Resources.Limits["nvidia.com/gpu"], ct.Resources.Requests["nvidia.com/gpu"]; got.String() != "2" || want.String() != "2" {
		t.Fatalf("nvidia.com/gpu limit %s request %s, want 2 and 2", got.String(), want.String())
	}
	if rc := sb.Spec.PodTemplate.Spec.RuntimeClassName; rc == nil || *rc != "nvidia" {
		t.Fatalf("runtimeClassName = %v, want the size's nvidia", rc)
	}
	if v := c.View(sb); v.Size != "shared" || v.GPU != 2 {
		t.Fatalf("View = size %q gpu %d, want shared with 2", v.Size, v.GPU)
	}
	if got := c.ResourcesOf(sb.Spec.SandboxBlueprint).GPU; got != 2 {
		t.Fatalf("ResourcesOf counts %d GPUs, want 2", got)
	}
}

func TestResizingAwayFromAGPUSizeDropsTheGPUAndItsRuntimeClass(t *testing.T) {
	c := newGPUConfig(t)
	sb := create(t, c, control.CreateInput{Name: "train", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "passthrough"}})
	large := c.Sizes["large"]
	resized := c.Apply(sb, control.Update{Name: "train", Size: &large}, now)
	ct := workspaceContainer(t, resized)
	if _, ok := ct.Resources.Limits["nvidia.com/gpu"]; ok {
		t.Fatalf("limits %v still hold a GPU", ct.Resources.Limits)
	}
	if _, ok := ct.Resources.Requests["nvidia.com/gpu"]; ok {
		t.Fatalf("requests %v still hold a GPU", ct.Resources.Requests)
	}
	if rc := resized.Spec.PodTemplate.Spec.RuntimeClassName; rc == nil || *rc != "kata" {
		t.Fatalf("runtimeClassName = %v, want kata again", rc)
	}
	if v := c.View(resized); v.Size != "large" || v.GPU != 0 {
		t.Fatalf("View = size %q gpu %d, want large without a GPU", v.Size, v.GPU)
	}
}

func TestParseConfigRefusesGPUSizesItCantRun(t *testing.T) {
	tests := []struct {
		name, from, to, want string
	}{
		{"a negative gpu", "gpu: 2,", "gpu: -1,", `size "shared": gpu must be 0 or more`},
		{"a runtime class without a gpu", "gpu: 2,", "", `size "shared" names runtimeClassName nvidia without a gpu`},
		{"a runtime class off the allow-list", "runtimeClassName: nvidia}", "runtimeClassName: kata}", `size "shared" asks for a gpu under runtimeClassName "kata", which is not one of the GPU RuntimeClasses`},
		{"no GPU resource", "resource: nvidia.com/gpu,", `resource: "",`, `size "passthrough" asks for a gpu, but gpu.resource is empty`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := control.ParseConfig([]byte(gpuSettingsWith(tt.from, tt.to)), chartTemplate(t), chartBuild(t))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseConfig error = %v, want one mentioning %q", err, tt.want)
			}
		})
	}
}

func TestDockerRunsOnlyWhereAdmissionAllowsItsPrivilege(t *testing.T) {
	c := newGPUConfig(t)
	for _, tt := range []struct {
		size string
		want error
	}{
		{"large", nil},
		{"passthrough", nil},
		{"shared", control.ErrPrivileged},
	} {
		sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: tt.size, Docker: true}})
		if err := c.Runnable(sb); !errors.Is(err, tt.want) {
			t.Errorf("Runnable(docker on %s) = %v, want %v", tt.size, err, tt.want)
		}
	}
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "shared", Desktop: true}})
	if err := c.Runnable(sb); err != nil {
		t.Errorf("Runnable(desktop on shared) = %v, want nil: the desktop runs unprivileged", err)
	}
}

func TestSizeGuideNamesEachSizesGPUsAndWhereTheyRun(t *testing.T) {
	got := newGPUConfig(t).SizeGuide()
	for _, want := range []string{
		"large requests 4 CPU and 8Gi memory, limited to 4 CPU and 8Gi memory;",
		"passthrough requests 4 CPU and 8Gi memory, limited to 4 CPU and 8Gi memory, with 1 GPU passed through to its VM",
		"shared requests 2 CPU and 4Gi memory, limited to 2 CPU and 4Gi memory, with 2 GPUs; it runs on the node's kernel, not in a VM, and can't run Docker",
		"Quota counts the limits and GPUs.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("SizeGuide() = %q, lacks %q", got, want)
		}
	}
}
