package control_test

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func workspaceContainer(t *testing.T, sb *agentsv1beta1.Sandbox) corev1.Container {
	t.Helper()
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		if ct.Name == control.Container {
			return ct
		}
	}
	t.Fatal("no workspace container")
	return corev1.Container{}
}

func create(t *testing.T, c control.Config, in control.CreateInput) *agentsv1beta1.Sandbox {
	t.Helper()
	parsed, err := c.ParseCreate("ada", in)
	if err != nil {
		t.Fatal(err)
	}
	return c.Render("ada", parsed, now)
}

func TestRenderBuildsAnOwnedWorkspaceFromTheTemplate(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main", Size: "large", Disk: "20Gi", TTL: "8h"})

	if sb.Name != "dev" || !control.Owns(sb, "ada") || control.Owns(sb, "bob") {
		t.Fatalf("rendered %s with labels %v, want dev owned by ada only", sb.Name, sb.Labels)
	}
	if sb.Spec.PodTemplate.ObjectMeta.Labels[workspace.Label] != "true" {
		t.Fatal("the pod template lost the workspace label, so the pod would escape the NetworkPolicy")
	}
	if rc := sb.Spec.PodTemplate.Spec.RuntimeClassName; rc == nil || *rc != "kata" {
		t.Fatalf("runtimeClassName = %v, want kata from the settings", rc)
	}
	ct := workspaceContainer(t, sb)
	if ct.Image != "ghcr.io/harville-labs/hatch/workspace:main" {
		t.Fatalf("image = %s", ct.Image)
	}
	if ct.Resources.Limits.Cpu().String() != "4" || ct.Resources.Limits.Memory().String() != "8Gi" {
		t.Fatalf("limits = %v, want the large size", ct.Resources.Limits)
	}
	if ct.Resources.Requests.Cpu().String() != "250m" {
		t.Fatalf("requests = %v, want the template's requests kept below the limits", ct.Resources.Requests)
	}
	if got := control.ResourcesOf(sb.Spec.SandboxBlueprint).Storage; got.String() != "20Gi" {
		t.Fatalf("home volume = %s, want 20Gi", got.String())
	}
	if sb.Spec.ShutdownTime == nil || !sb.Spec.ShutdownTime.Time.Equal(now.Add(8*time.Hour)) || *sb.Spec.ShutdownPolicy != agentsv1beta1.ShutdownPolicyRetain {
		t.Fatalf("lifecycle = %+v, want shutdown in 8h keeping the home volume", sb.Spec.Lifecycle)
	}
	if got := control.ResourcesOf(c.Template.Spec.SandboxBlueprint).Storage; got.String() != "30Gi" {
		t.Fatal("Render changed the shared template")
	}
}

func TestDockerAddsTheDaemonAndItsVolumes(t *testing.T) {
	c := newConfig(t)
	plain := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main"})
	docker := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main", Docker: true})
	if control.HasDocker(plain) || !control.HasDocker(docker) {
		t.Fatalf("HasDocker: plain %v, docker %v", control.HasDocker(plain), control.HasDocker(docker))
	}
	p, d := control.ResourcesOf(plain.Spec.SandboxBlueprint), control.ResourcesOf(docker.Spec.SandboxBlueprint)
	if p.Storage.String() != "10Gi" || d.Storage.String() != "30Gi" || d.CPU.Cmp(p.CPU) <= 0 {
		t.Fatalf("plain %+v, docker %+v: the daemon's limits and volume must count against the quota", p, d)
	}
	for _, v := range plain.Spec.PodTemplate.Spec.Volumes {
		if v.Name == "docker-socket" {
			t.Fatal("a workspace without docker keeps the docker socket volume")
		}
	}
	if !c.View(docker).Docker || c.View(plain).Docker {
		t.Fatal("View misreports docker")
	}
}

func TestRenderWithoutTTLNeverExpiresAndClampsRequests(t *testing.T) {
	c := newConfig(t)
	c.Sizes["tiny"] = control.Size{CPU: resource.MustParse("100m"), Memory: resource.MustParse("256Mi")}
	sb := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main", Size: "tiny"})
	if sb.Spec.ShutdownTime != nil || sb.Spec.ShutdownPolicy != nil {
		t.Fatalf("lifecycle = %+v, want none", sb.Spec.Lifecycle)
	}
	req := workspaceContainer(t, sb).Resources.Requests
	if req.Cpu().String() != "100m" || req.Memory().String() != "256Mi" {
		t.Fatalf("requests = %v, want them lowered to the tiny limits", req)
	}
}

func TestApplyChangesOnlyTheGivenFields(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main", TTL: "1h"})
	later := now.Add(time.Hour)

	same := control.Apply(sb, control.Update{Name: "dev"}, later)
	if workspaceContainer(t, same).Image != "ghcr.io/harville-labs/hatch/workspace:main" || !same.Spec.ShutdownTime.Equal(sb.Spec.ShutdownTime) {
		t.Fatal("an empty update changed the workspace")
	}
	large := c.Sizes["large"]
	changed := control.Apply(sb, control.Update{Name: "dev", Image: "docker.io/library/debian:13", Size: &large, TTL: 2 * time.Hour, SetTTL: true}, later)
	ct := workspaceContainer(t, changed)
	if ct.Image != "docker.io/library/debian:13" || ct.Resources.Limits.Cpu().String() != "4" {
		t.Fatalf("image %s limits %v, want the new image and the large size", ct.Image, ct.Resources.Limits)
	}
	if want := metav1.NewTime(later.Add(2 * time.Hour)); !changed.Spec.ShutdownTime.Equal(&want) {
		t.Fatalf("shutdownTime = %v, want two hours after the update", changed.Spec.ShutdownTime)
	}
	cleared := control.Apply(sb, control.Update{Name: "dev", SetTTL: true}, later)
	if cleared.Spec.ShutdownTime != nil {
		t.Fatal("ttl 0 kept the expiry")
	}
	if workspaceContainer(t, sb).Image != "ghcr.io/harville-labs/hatch/workspace:main" {
		t.Fatal("Apply changed its input")
	}
}

func TestClaimDeletesTheWorkspaceAtItsTTL(t *testing.T) {
	claim := control.Claim("ada", control.Request{Pool: "fast", TTL: time.Hour}, now)
	if !strings.HasPrefix(claim.GenerateName, "ada-") || claim.Labels[workspace.OwnerLabel] != "ada" || claim.Spec.WarmPoolRef.Name != "fast" {
		t.Fatalf("claim = %+v", claim.ObjectMeta)
	}
	if !claim.Spec.Lifecycle.ShutdownTime.Time.Equal(now.Add(time.Hour)) || claim.Spec.Lifecycle.ShutdownPolicy != "Delete" {
		t.Fatalf("lifecycle = %+v, want deletion in an hour", claim.Spec.Lifecycle)
	}
}
