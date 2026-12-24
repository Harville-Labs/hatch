package control_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
)

func res(cpu, memory, storage string) control.Resources {
	return control.Resources{CPU: resource.MustParse(cpu), Memory: resource.MustParse(memory), Storage: resource.MustParse(storage)}
}

func TestAdmit(t *testing.T) {
	quota := hatchv1alpha1.Quota{
		Workspaces: 2,
		CPU:        resource.MustParse("4"),
		Memory:     resource.MustParse("8Gi"),
		Storage:    resource.MustParse("30Gi"),
		GPU:        1,
	}
	one := res("2", "4Gi", "10Gi")
	gpu := one
	gpu.GPU = 1
	tests := []struct {
		name          string
		before, after []control.Resources
		want          string
	}{
		{"a first workspace within quota", nil, []control.Resources{one}, ""},
		{"filling the quota exactly", []control.Resources{one}, []control.Resources{one, one}, ""},
		{"one workspace too many", []control.Resources{one, res("0", "0", "0")}, []control.Resources{one, res("0", "0", "0"), res("0", "0", "0")}, "3 workspaces would exceed the quota of 2"},
		{"too much cpu", []control.Resources{one}, []control.Resources{one, res("2500m", "1Gi", "1Gi")}, "cpu would total 4500m, above the quota of 4"},
		{"too much memory", nil, []control.Resources{res("1", "9Gi", "1Gi")}, "memory would total 9Gi"},
		{"too much storage", nil, []control.Resources{res("1", "1Gi", "31Gi")}, "storage would total 31Gi"},
		{"growing a workspace past the cpu quota", []control.Resources{one, one}, []control.Resources{one, res("3", "4Gi", "10Gi")}, "cpu would total 5"},
		{"shrinking while over a lowered quota", []control.Resources{res("8", "16Gi", "10Gi")}, []control.Resources{res("6", "16Gi", "10Gi")}, ""},
		{"a GPU within quota", []control.Resources{one}, []control.Resources{one, gpu}, ""},
		{"one GPU too many", []control.Resources{gpu}, []control.Resources{gpu, gpu}, "gpu would total 2, above the quota of 1"},
		{"keeping GPUs over a lowered quota", []control.Resources{gpu, gpu}, []control.Resources{gpu, gpu}, ""},
		{"restarting while over a lowered quota", []control.Resources{one, one, one}, []control.Resources{one, one, one}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := control.Admit(quota, tt.before, tt.after)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("Admit refused: %v", err)
				}
				return
			}
			if !errors.Is(err, control.ErrQuota) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Admit error = %v, want ErrQuota mentioning %q", err, tt.want)
			}
		})
	}
}

func TestReportSumsWhatTheWorkspacesCountAgainstTheQuota(t *testing.T) {
	quota := hatchv1alpha1.Quota{Workspaces: 3, CPU: resource.MustParse("8"), Memory: resource.MustParse("16Gi"), Storage: resource.MustParse("100Gi")}
	quota.GPU = 2
	gpu := res("500m", "1Gi", "20Gi")
	gpu.GPU = 1
	used := control.UsageOf([]control.Resources{res("2", "4Gi", "10Gi"), gpu})
	got := control.Report(quota, used)
	want := control.QuotaReport{
		Quota: control.Totals{Workspaces: 3, CPU: "8", Memory: "16Gi", Storage: "100Gi", GPU: 2},
		Used:  control.Totals{Workspaces: 2, CPU: "2500m", Memory: "5Gi", Storage: "30Gi", GPU: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Report = %+v, want %+v", got, want)
	}
	if empty := control.Report(quota, control.UsageOf(nil)).Used; empty != (control.Totals{CPU: "0", Memory: "0", Storage: "0"}) {
		t.Fatalf("Report with no workspaces used %+v, want zeros", empty)
	}
}

func TestResourcesOfCountsEveryContainerAndVolume(t *testing.T) {
	c := newConfig(t)
	sb := c.Template.DeepCopy()
	got := c.ResourcesOf(sb.Spec.SandboxBlueprint)
	if got.CPU.String() != "5" || got.Memory.String() != "9Gi" || got.Storage.String() != "30Gi" {
		t.Fatalf("ResourcesOf(chart template with docker and desktop) = cpu %s memory %s storage %s, want the three containers' limits 5, 9Gi and both volumes' 30Gi",
			got.CPU.String(), got.Memory.String(), got.Storage.String())
	}
	sb = create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "medium"}})
	sidecar := sb.Spec.PodTemplate.Spec.Containers[0].DeepCopy()
	sidecar.Name = "docker"
	sidecar.Resources.Limits = nil
	sb.Spec.PodTemplate.Spec.Containers = append(sb.Spec.PodTemplate.Spec.Containers, *sidecar)
	got = c.ResourcesOf(sb.Spec.SandboxBlueprint)
	if got.CPU.String() != "2250m" || got.Memory.String() != "4608Mi" {
		t.Fatalf("ResourcesOf with a sidecar without limits = cpu %s memory %s, want its requests added", got.CPU.String(), got.Memory.String())
	}
}

func workspaceOf(name string, mode agentsv1beta1.SandboxOperatingMode, annotations map[string]string) agentsv1beta1.Sandbox {
	sb := agentsv1beta1.Sandbox{ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: annotations}}
	sb.Spec.OperatingMode = mode
	sb.Spec.PodTemplate.Spec.Containers = []corev1.Container{{Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{
		corev1.ResourceCPU: resource.MustParse("2"), corev1.ResourceMemory: resource.MustParse("4Gi"), "nvidia.com/gpu": resource.MustParse("1"),
	}}}}
	sb.Spec.VolumeClaimTemplates = []agentsv1beta1.PersistentVolumeClaimTemplate{{Spec: corev1.PersistentVolumeClaimSpec{
		Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")}},
	}}}
	return sb
}

func TestASleepingWorkspaceHoldsOnlyItsVolumesUntilItWakes(t *testing.T) {
	const awake, asleep = agentsv1beta1.SandboxOperatingModeRunning, agentsv1beta1.SandboxOperatingModeSuspended
	c := control.Config{GPU: control.GPU{Resource: "nvidia.com/gpu"}}
	running, sleeping := workspaceOf("a", awake, nil), workspaceOf("b", asleep, nil)
	restarting := workspaceOf("c", asleep, map[string]string{idle.RestartingAnnotation: idle.Yes})
	for _, tt := range []struct {
		sb   agentsv1beta1.Sandbox
		want string
		gpu  int64
	}{{running, "2", 1}, {sleeping, "0", 0}, {restarting, "2", 1}} {
		held := c.Held(&tt.sb)
		if held.CPU.String() != tt.want || held.GPU != tt.gpu || held.Storage.String() != "10Gi" {
			t.Errorf("%s holds %+v, want %s CPU, %d GPUs and its 10Gi volume", tt.sb.Name, held, tt.want, tt.gpu)
		}
	}

	quota := hatchv1alpha1.Quota{Workspaces: 2, CPU: resource.MustParse("3"), Memory: resource.MustParse("8Gi"), Storage: resource.MustParse("20Gi"), GPU: 2}
	owned := []agentsv1beta1.Sandbox{running, sleeping}
	if err := c.AdmitWake(quota, owned, "b"); !errors.Is(err, control.ErrQuota) || !strings.Contains(err.Error(), "cpu would total 4") {
		t.Errorf("waking b beside a = %v, want over the cpu quota", err)
	}
	if err := c.AdmitWake(quota, owned[1:], "b"); err != nil {
		t.Errorf("waking b alone = %v, want admitted", err)
	}
	if err := c.AdmitWake(quota, owned, "a"); err != nil {
		t.Errorf("waking a, which is awake, = %v, want admitted", err)
	}
}
