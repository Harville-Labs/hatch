package control_test

import (
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func censusUser(name string, workspaces int32) *hatchv1alpha1.User {
	return &hatchv1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       hatchv1alpha1.UserSpec{Quota: hatchv1alpha1.Quota{Workspaces: workspaces, CPU: resource.MustParse("8")}},
	}
}

func buildJob(owner string, done batchv1.JobConditionType) batchv1.Job {
	job := batchv1.Job{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{workspace.BuildLabel: "true", workspace.OwnerLabel: owner}}}
	if done != "" {
		job.Status.Conditions = []batchv1.JobCondition{{Type: done, Status: corev1.ConditionTrue}}
	}
	return job
}

func TestCensusCountsUsageAsAdmitDoesAndOwnersOnlyByUser(t *testing.T) {
	c := newConfig(t)
	large := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "large"}})
	stray := create(t, c, control.CreateInput{Name: "stray", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	stray.Labels[workspace.OwnerLabel] = "nobody"
	stray.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended

	census := c.Census(
		[]*hatchv1alpha1.User{censusUser("ada", 2), censusUser("bob", 1)},
		[]agentsv1beta1.Sandbox{*large, *stray},
		[]batchv1.Job{buildJob("ada", batchv1.JobFailed), buildJob("ada", batchv1.JobComplete), buildJob("ada", ""), buildJob("mallory", batchv1.JobFailed)},
	)

	want := []control.WorkspaceCensus{{Name: "dev", Owner: "ada", State: "starting", Size: "large"}, {Name: "stray", Owner: "", State: "suspended", Size: "small"}}
	if len(census.Workspaces) != 2 || census.Workspaces[0] != want[0] || census.Workspaces[1] != want[1] {
		t.Fatalf("workspaces = %+v, want %+v", census.Workspaces, want)
	}
	usage := map[string]control.Usage{}
	for _, u := range census.Users {
		usage[u.Name] = u.Used
	}
	admitted := control.UsageOf([]control.Resources{c.ResourcesOf(large.Spec.SandboxBlueprint)})
	if got := usage["ada"]; got.Workspaces != 1 || got.CPU.Cmp(admitted.CPU) != 0 || got.Memory.Cmp(admitted.Memory) != 0 || got.Storage.Cmp(admitted.Storage) != 0 {
		t.Fatalf("ada uses %+v, want what UsageOf counts: %+v", got, admitted)
	}
	if got := usage["bob"]; got.Workspaces != 0 {
		t.Fatalf("bob uses %d workspaces, want 0", got.Workspaces)
	}
	wantBuilds := map[control.BuildCount]int{
		{Owner: "ada", State: "failed"}: 1, {Owner: "ada", State: "succeeded"}: 1, {Owner: "ada", State: "running"}: 1, {Owner: "", State: "failed"}: 1,
	}
	if len(census.Builds) != len(wantBuilds) {
		t.Fatalf("builds = %v, want %v", census.Builds, wantBuilds)
	}
	for k, n := range wantBuilds {
		if census.Builds[k] != n {
			t.Fatalf("builds = %v, want %v", census.Builds, wantBuilds)
		}
	}
}
