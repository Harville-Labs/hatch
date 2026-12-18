package control_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func withLogins(c control.Config) control.Config {
	c.Logins = control.Logins{Enabled: true, StorageClassName: "longhorn-rwx", Size: resource.MustParse("64Mi")}
	return c
}

func loginInit(t *testing.T, sb *agentsv1beta1.Sandbox) corev1.Container {
	t.Helper()
	pod := sb.Spec.PodTemplate.Spec
	if len(pod.InitContainers) == 0 || pod.InitContainers[0].Name != control.LoginContainer {
		t.Fatalf("init containers = %v, want %s first", pod.InitContainers, control.LoginContainer)
	}
	return pod.InitContainers[0]
}

func loginVolumes(sb *agentsv1beta1.Sandbox) []corev1.Volume {
	var found []corev1.Volume
	for _, v := range sb.Spec.PodTemplate.Spec.Volumes {
		if v.Name == control.LoginVolume {
			found = append(found, v)
		}
	}
	return found
}

func TestAWorkspaceBindsEachSharedLoginFromItsOwnersVolume(t *testing.T) {
	c := withLogins(newConfig(t))
	for _, owner := range []workspace.Name{"ada", "bob"} {
		in, err := c.ParseCreate(owner, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true, Desktop: true}})
		if err != nil {
			t.Fatal(err)
		}
		sb := c.Render(owner, in, now)
		volumes := loginVolumes(sb)
		if len(volumes) != 1 || volumes[0].PersistentVolumeClaim == nil || volumes[0].PersistentVolumeClaim.ClaimName != control.LoginClaim(owner) {
			t.Fatalf("%s's login volumes = %+v, want only claim %s", owner, volumes, control.LoginClaim(owner))
		}
		ws := workspaceContainer(t, sb)
		init := loginInit(t, sb)
		if init.Image != ws.Image || !equality.Semantic.DeepEqual(init.SecurityContext, ws.SecurityContext) {
			t.Fatalf("init container runs %s with %+v, want the workspace's image %s and security context %+v", init.Image, init.SecurityContext, ws.Image, ws.SecurityContext)
		}
		for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
			var mounts []corev1.VolumeMount
			for _, m := range ct.VolumeMounts {
				if m.Name == control.LoginVolume {
					mounts = append(mounts, m)
				}
			}
			want := []corev1.VolumeMount(nil)
			if ct.Name == control.Container {
				want = []corev1.VolumeMount{
					{Name: control.LoginVolume, MountPath: "/home/hatch/.claude/.credentials.json", SubPath: "claude/.credentials.json"},
					{Name: control.LoginVolume, MountPath: "/home/hatch/.config/gh", SubPath: "github"},
					{Name: control.LoginVolume, MountPath: "/home/hatch/.config/glab-cli", SubPath: "gitlab"},
				}
			}
			if !reflect.DeepEqual(mounts, want) {
				t.Errorf("container %s mounts the login volume as %+v, want %+v", ct.Name, mounts, want)
			}
		}
	}
}

func TestRenderWithoutLoginsAddsNoLoginVolume(t *testing.T) {
	sb := create(t, newConfig(t), control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	if len(loginVolumes(sb)) != 0 || len(sb.Spec.PodTemplate.Spec.InitContainers) != 0 {
		t.Fatalf("volumes %v and init containers %v, want no login volume or init container", sb.Spec.PodTemplate.Spec.Volumes, sb.Spec.PodTemplate.Spec.InitContainers)
	}
}

func TestApplyAddsLoginsOnceFollowsTheImageAndRemovesThemWhenTurnedOff(t *testing.T) {
	plain := newConfig(t)
	c := withLogins(plain)
	sb := create(t, plain, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})

	adopted := c.Apply(sb, control.Update{}, now)
	if len(loginVolumes(adopted)) != 1 || loginInit(t, adopted).Name != control.LoginContainer {
		t.Fatal("update didn't add the login volume to a workspace made before logins were enabled")
	}
	if again := c.Apply(adopted, control.Update{}, now); !equality.Semantic.DeepEqual(again, adopted) {
		t.Fatal("applying twice changed the workspace; the login wiring must converge")
	}
	rebased := c.Apply(adopted, control.Update{Image: "docker.io/library/debian:13"}, now)
	if got := loginInit(t, rebased).Image; got != "docker.io/library/debian:13" || len(rebased.Spec.PodTemplate.Spec.InitContainers) != 1 {
		t.Fatalf("after a new image the init container runs %s among %d init containers, want the new image once", got, len(rebased.Spec.PodTemplate.Spec.InitContainers))
	}
	off := plain.Apply(adopted, control.Update{}, now)
	if !equality.Semantic.DeepEqual(off.Spec.PodTemplate.Spec, sb.Spec.PodTemplate.Spec) {
		t.Fatal("applying with logins disabled left login wiring behind")
	}
}

func TestLoginVolumeClaimIsReadWriteManyAndDiesWithItsUser(t *testing.T) {
	user := &hatchv1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: "ada", UID: "u-1"}}
	pvc := withLogins(newConfig(t)).LoginVolumeClaim(user)
	if pvc.Name != "hatch-login-ada" || pvc.Labels[workspace.OwnerLabel] != "ada" {
		t.Fatalf("claim %s labeled %v, want hatch-login-ada owned by ada", pvc.Name, pvc.Labels)
	}
	want := []metav1.OwnerReference{{APIVersion: "hatch.harville.dev/v1alpha1", Kind: "User", Name: "ada", UID: "u-1"}}
	if !reflect.DeepEqual(pvc.OwnerReferences, want) {
		t.Fatalf("owner references = %+v, want %+v", pvc.OwnerReferences, want)
	}
	if !reflect.DeepEqual(pvc.Spec.AccessModes, []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany}) ||
		*pvc.Spec.StorageClassName != "longhorn-rwx" || pvc.Spec.Resources.Requests.Storage().String() != "64Mi" {
		t.Fatalf("spec = %+v, want 64Mi ReadWriteMany on longhorn-rwx", pvc.Spec)
	}
}

func TestParseConfigRefusesLoginsWithoutAStorageClass(t *testing.T) {
	for _, logins := range []string{"logins: {enabled: true, size: 64Mi}", `logins: {enabled: true, storageClassName: rwx, size: "0"}`} {
		if _, err := control.ParseConfig([]byte(settings+logins), chartTemplate(t), chartBuild(t)); err == nil {
			t.Errorf("ParseConfig accepted %s", logins)
		}
	}
}

func runLoginInit(t *testing.T, sb *agentsv1beta1.Sandbox, volume, home string) {
	t.Helper()
	args := loginInit(t, sb).Command
	args[4], args[5] = volume, home
	if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
		t.Fatalf("login init: %v: %s", err, out)
	}
}

func TestTheLoginInitCreatesTheFilesAndMovesAnExistingLoginToTheVolume(t *testing.T) {
	sb := create(t, withLogins(newConfig(t)), control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	volume, home := t.TempDir(), t.TempDir()
	runLoginInit(t, sb, volume, home)
	shared, file := filepath.Join(volume, "claude/.credentials.json"), filepath.Join(home, ".claude/.credentials.json")
	if read(shared) != "" || read(file) != "" {
		t.Fatal("a first start must leave both files empty, which Claude Code reads as logged out")
	}
	if info, _ := os.Stat(shared); info.Mode().Perm() != 0o600 {
		t.Fatalf("shared login mode = %v, want 0600", info.Mode().Perm())
	}

	volume, home = t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude/.credentials.json"), []byte("own"), 0o600); err != nil {
		t.Fatal(err)
	}
	runLoginInit(t, sb, volume, home)
	if got := read(filepath.Join(volume, "claude/.credentials.json")); got != "own" {
		t.Fatalf("shared login = %q, want the workspace's own login moved in", got)
	}

	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".claude/.credentials.json"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	runLoginInit(t, sb, volume, other)
	if got := read(filepath.Join(volume, "claude/.credentials.json")); got != "own" {
		t.Fatalf("shared login = %q, want the shared login kept over another workspace's copy", got)
	}
}
