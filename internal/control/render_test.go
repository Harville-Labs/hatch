package control_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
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
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "large", Disk: "20Gi", TTL: "8h"}})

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
	if ct.Image != "ghcr.io/harville-labs/hatch/workspace:latest" {
		t.Fatalf("image = %s", ct.Image)
	}
	if ct.Resources.Limits.Cpu().String() != "4" || ct.Resources.Limits.Memory().String() != "8Gi" {
		t.Fatalf("limits = %v, want the large size", ct.Resources.Limits)
	}
	if ct.Resources.Requests.Cpu().String() != "4" || ct.Resources.Requests.Memory().String() != "8Gi" {
		t.Fatalf("requests = %v, want the large size's limits, which it requests by default", ct.Resources.Requests)
	}
	if got := c.ResourcesOf(sb.Spec.SandboxBlueprint).Storage; got.String() != "20Gi" {
		t.Fatalf("home volume = %s, want 20Gi", got.String())
	}
	if sb.Spec.ShutdownTime == nil || !sb.Spec.ShutdownTime.Time.Equal(now.Add(8*time.Hour)) || *sb.Spec.ShutdownPolicy != agentsv1beta1.ShutdownPolicyRetain {
		t.Fatalf("lifecycle = %+v, want shutdown in 8h keeping the home volume", sb.Spec.Lifecycle)
	}
	if got := c.ResourcesOf(c.Template.Spec.SandboxBlueprint).Storage; got.String() != "30Gi" {
		t.Fatal("Render changed the shared template")
	}
}

func TestDockerAddsTheDaemonAndItsVolumes(t *testing.T) {
	c := newConfig(t)
	plain := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	docker := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true}})
	if control.Docker.In(plain) || !control.Docker.In(docker) || control.Desktop.In(docker) {
		t.Fatalf("Docker.In: plain %v, docker %v", control.Docker.In(plain), control.Docker.In(docker))
	}
	p, d := c.ResourcesOf(plain.Spec.SandboxBlueprint), c.ResourcesOf(docker.Spec.SandboxBlueprint)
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

func TestDesktopAddsTheDisplayAndSharesItsSocketWithTheWorkspace(t *testing.T) {
	c := newConfig(t)
	plain := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	desktop := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Desktop: true}})
	if control.Desktop.In(plain) || !control.Desktop.In(desktop) || control.Docker.In(desktop) {
		t.Fatalf("Desktop.In: plain %v, desktop %v", control.Desktop.In(plain), control.Desktop.In(desktop))
	}
	p, d := c.ResourcesOf(plain.Spec.SandboxBlueprint), c.ResourcesOf(desktop.Spec.SandboxBlueprint)
	if d.CPU.Cmp(p.CPU) <= 0 || d.Memory.Cmp(p.Memory) <= 0 || d.Storage.Cmp(p.Storage) != 0 {
		t.Fatalf("plain %+v, desktop %+v: the desktop's limits must count against the quota, and it adds no volume", p, d)
	}
	mounts := func(sb *agentsv1beta1.Sandbox) bool {
		for _, m := range workspaceContainer(t, sb).VolumeMounts {
			if m.Name == "x11" && m.MountPath == "/tmp/.X11-unix" {
				return true
			}
		}
		return false
	}
	if !mounts(desktop) || mounts(plain) {
		t.Fatal("only a desktop workspace's container mounts the X socket directory")
	}
	for _, ct := range desktop.Spec.PodTemplate.Spec.Containers {
		if ct.Name != "desktop" {
			continue
		}
		sc := ct.SecurityContext
		if sc == nil || sc.Privileged != nil || sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation || len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" {
			t.Fatalf("desktop securityContext = %+v, want unprivileged with every capability dropped", sc)
		}
	}
	if !c.View(desktop).Desktop || c.View(plain).Desktop {
		t.Fatal("View misreports desktop")
	}
}

func TestRenderWithoutTTLNeverExpires(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	if sb.Spec.ShutdownTime != nil || sb.Spec.ShutdownPolicy != nil {
		t.Fatalf("lifecycle = %+v, want none", sb.Spec.Lifecycle)
	}
}

func TestEverySizeSetsTheWorkspacesRequestsAndLimits(t *testing.T) {
	c := newConfig(t)
	want := map[string][4]string{
		"small":  {"500m", "2Gi", "1", "2Gi"},
		"medium": {"250m", "512Mi", "2", "4Gi"},
		"large":  {"4", "8Gi", "4", "8Gi"},
	}
	for _, name := range c.SizeNames() {
		r := workspaceContainer(t, create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: name}})).Resources
		got := [4]string{r.Requests.Cpu().String(), r.Requests.Memory().String(), r.Limits.Cpu().String(), r.Limits.Memory().String()}
		if got != want[name] {
			t.Errorf("%s: requests cpu, memory and limits cpu, memory = %v, want %v", name, got, want[name])
		}
		if r.Requests.StorageEphemeral().String() != "1Gi" || r.Limits.StorageEphemeral().String() != "10Gi" {
			t.Errorf("%s: ephemeral storage %v / %v, want the template's kept", name, r.Requests, r.Limits)
		}
	}
	shrunk := c.Apply(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "large"}}),
		control.Update{Name: "dev", Size: ptr(c.Sizes["small"])}, now)
	if r := workspaceContainer(t, shrunk).Resources; r.Requests.Cpu().String() != "500m" || r.Limits.Memory().String() != "2Gi" {
		t.Fatalf("a large workspace updated to small has %v / %v", r.Requests, r.Limits)
	}
}

func ptr[T any](v T) *T { return &v }

func TestApplyChangesOnlyTheGivenFields(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", TTL: "1h"}})
	later := now.Add(time.Hour)

	same := c.Apply(sb, control.Update{Name: "dev"}, later)
	if workspaceContainer(t, same).Image != "ghcr.io/harville-labs/hatch/workspace:latest" || !same.Spec.ShutdownTime.Equal(sb.Spec.ShutdownTime) {
		t.Fatal("an empty update changed the workspace")
	}
	large := c.Sizes["large"]
	changed := c.Apply(sb, control.Update{Name: "dev", Image: "docker.io/library/debian:13", Size: &large, TTL: 2 * time.Hour, SetTTL: true}, later)
	ct := workspaceContainer(t, changed)
	if ct.Image != "docker.io/library/debian:13" || ct.Resources.Limits.Cpu().String() != "4" {
		t.Fatalf("image %s limits %v, want the new image and the large size", ct.Image, ct.Resources.Limits)
	}
	if want := metav1.NewTime(later.Add(2 * time.Hour)); !changed.Spec.ShutdownTime.Equal(&want) {
		t.Fatalf("shutdownTime = %v, want two hours after the update", changed.Spec.ShutdownTime)
	}
	cleared := c.Apply(sb, control.Update{Name: "dev", SetTTL: true}, later)
	if cleared.Spec.ShutdownTime != nil {
		t.Fatal("ttl 0 kept the expiry")
	}
	if workspaceContainer(t, sb).Image != "ghcr.io/harville-labs/hatch/workspace:latest" {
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

func TestAWorkspaceMountsOnlyItsOwnersEnvironmentSecret(t *testing.T) {
	c := newConfig(t)
	for _, owner := range []workspace.Name{"ada", "bob"} {
		in, err := c.ParseCreate(owner, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true}})
		if err != nil {
			t.Fatal(err)
		}
		sb := c.Render(owner, in, now)
		pod := sb.Spec.PodTemplate
		if pod.ObjectMeta.Labels[workspace.OwnerLabel] != string(owner) {
			t.Fatalf("pod labels = %v, want the owner %s, which admission checks the Secret against", pod.ObjectMeta.Labels, owner)
		}
		var secrets []string
		for _, v := range pod.Spec.Volumes {
			if v.Secret != nil && strings.HasPrefix(v.Secret.SecretName, control.EnvSecretPrefix) {
				secrets = append(secrets, v.Secret.SecretName)
				if v.Secret.Optional == nil || !*v.Secret.Optional {
					t.Fatal("the environment Secret must be optional, so a User without one can still start workspaces")
				}
			}
		}
		if len(secrets) != 1 || secrets[0] != control.EnvSecret(owner) {
			t.Fatalf("%s's workspace mounts environment Secrets %v, want only %s", owner, secrets, control.EnvSecret(owner))
		}
		for _, ct := range pod.Spec.Containers {
			mounted := false
			for _, m := range ct.VolumeMounts {
				if m.Name == control.EnvVolume {
					mounted = m.MountPath == control.EnvDir && m.ReadOnly
				}
			}
			if mounted != (ct.Name == control.Container) {
				t.Fatalf("container %s mounts the environment: %t; only the workspace container may, read-only at %s", ct.Name, mounted, control.EnvDir)
			}
		}
	}
}

func TestSocketVolumesAreMemoryBackedSoTheyWorkInsideAVM(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true, Desktop: true}})
	found := 0
	for _, v := range sb.Spec.PodTemplate.Spec.Volumes {
		if v.Name != "docker-socket" && v.Name != "x11" {
			continue
		}
		found++
		if v.EmptyDir == nil || v.EmptyDir.Medium != corev1.StorageMediumMemory {
			t.Errorf("volume %s holds a Unix socket shared between containers and must be emptyDir with medium: Memory; a disk-backed emptyDir reaches a Kata VM over virtiofs, which refuses connections to a socket another container created", v.Name)
		}
	}
	if found != 2 {
		t.Fatalf("found %d of the docker-socket and x11 volumes, want 2", found)
	}
}

func TestDockerKeepsItsImagesOnABlockVolumeSoOverlayfsWorksInsideAVM(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true}})
	claims := 0
	for _, v := range sb.Spec.VolumeClaimTemplates {
		if v.Name != "docker" {
			continue
		}
		claims++
		if v.Spec.VolumeMode == nil || *v.Spec.VolumeMode != corev1.PersistentVolumeBlock {
			t.Error("the docker claim must have volumeMode: Block; a Kata VM sees a filesystem volume over virtiofs, which overlayfs can't use as its upper layer")
		}
	}
	if claims != 1 {
		t.Fatalf("found %d docker claims, want 1", claims)
	}
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		if slices.ContainsFunc(ct.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == "docker" }) {
			t.Errorf("container %s mounts the docker volume as a filesystem", ct.Name)
		}
		devices := slices.ContainsFunc(ct.VolumeDevices, func(d corev1.VolumeDevice) bool {
			return d.Name == "docker" && d.DevicePath == "/dev/hatch-docker"
		})
		if devices != (ct.Name == control.Docker.Container) {
			t.Errorf("container %s: has the docker device at /dev/hatch-docker = %v; only the daemon, whose start script formats and mounts it, may", ct.Name, devices)
		}
	}
}
