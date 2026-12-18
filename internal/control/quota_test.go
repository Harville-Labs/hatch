package control_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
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
