package control

import (
	batchv1 "k8s.io/api/batch/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// Census is what the hatch API reports to operators about every User's
// workspaces and builds. An owner is a User's name, or empty when a workspace
// or build names no User, so owner values never outnumber Users.
type Census struct {
	Users      []UserCensus
	Workspaces []WorkspaceCensus
	Builds     map[BuildCount]int
}

type UserCensus struct {
	Name  string
	Quota hatchv1alpha1.Quota
	Used  Usage
}

type WorkspaceCensus struct {
	Name, Owner, State, Size string
}

type BuildCount struct {
	Owner, State string
}

// Census counts usage with UsageOf, the sum Admit checks, so what operators
// see is what quota enforces.
func (c Config) Census(users []*hatchv1alpha1.User, sandboxes []agentsv1beta1.Sandbox, jobs []batchv1.Job) Census {
	owners := make(map[string]bool, len(users))
	for _, u := range users {
		owners[u.Name] = true
	}
	ownerOf := func(labels map[string]string) string {
		if name := labels[workspace.OwnerLabel]; owners[name] {
			return name
		}
		return ""
	}

	held := map[string][]Resources{}
	census := Census{Builds: map[BuildCount]int{}}
	for i := range sandboxes {
		sb := &sandboxes[i]
		view := c.View(sb)
		owner := ownerOf(sb.Labels)
		census.Workspaces = append(census.Workspaces, WorkspaceCensus{Name: sb.Name, Owner: owner, State: view.State, Size: view.Size})
		held[owner] = append(held[owner], c.ResourcesOf(sb.Spec.SandboxBlueprint))
	}
	for _, u := range users {
		census.Users = append(census.Users, UserCensus{Name: u.Name, Quota: u.Spec.Quota, Used: UsageOf(held[u.Name])})
	}
	for i := range jobs {
		census.Builds[BuildCount{Owner: ownerOf(jobs[i].Labels), State: buildState(&jobs[i])}]++
	}
	return census
}

// buildState reads a build's state from its Job alone. ViewBuild also fails a
// completed build whose push reported no digest; that needs the pod's output.
func buildState(job *batchv1.Job) string {
	switch {
	case condition(job, batchv1.JobFailed) != nil:
		return BuildFailed
	case condition(job, batchv1.JobComplete) != nil:
		return BuildSucceeded
	default:
		return BuildRunning
	}
}
