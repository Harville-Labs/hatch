package control_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func forgeLogin(t *testing.T, name string) control.Login {
	t.Helper()
	l, err := withLogins(newConfig(t)).ParseLogin(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAForgeLoginJobLinksItsHostWithHatchForgeAndBindsItsWholeConfigDirectory(t *testing.T) {
	c := withLogins(newConfig(t))
	github := forgeLogin(t, "github")
	job, err := c.LoginJob("ada", github, control.LogIn, "github.example.com", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if job.Name != "hatch-login-ada-github" || control.LoginHost(job) != "github.example.com" || job.Labels[workspace.LoginLabel] != "github" {
		t.Fatalf("job %s labeled %v annotated %v, want hatch-login-ada-github for github.example.com", job.Name, job.Labels, job.Annotations)
	}
	ct := job.Spec.Template.Spec.Containers[0]
	want := "/usr/bin/tini -- hatch-login --listen :8224 --forge github -- hatch-forge login github github.example.com repo,read:org,gist,workflow"
	if got := strings.Join(ct.Command, " "); got != want {
		t.Fatalf("command = %q, want %q", got, want)
	}
	bound := corev1.VolumeMount{Name: control.LoginVolume, MountPath: "/home/hatch/.config/gh", SubPath: "github"}
	if !slices.ContainsFunc(ct.VolumeMounts, func(m corev1.VolumeMount) bool { return equality.Semantic.DeepEqual(m, bound) }) {
		t.Fatalf("mounts = %+v, want ~/.config/gh bound from the volume's github directory", ct.VolumeMounts)
	}

	out, err := c.LoginJob("ada", forgeLogin(t, "gitlab"), control.LogOut, "gitlab.example.com", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(out.Spec.Template.Spec.Containers[0].Command, " "); got != "/usr/bin/tini -- hatch-forge logout gitlab gitlab.example.com" {
		t.Fatalf("logout command = %q", got)
	}
}

func TestViewLoginShowsAForgesHostAccountAndDeviceCodeButNeverAToken(t *testing.T) {
	github := forgeLogin(t, "github")
	started := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	claim := func(o control.LoginOutcome) *corev1.PersistentVolumeClaim {
		return &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Annotations: control.LoginRecord(github, o, started)}}
	}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
		CreationTimestamp: metav1.NewTime(started),
		Labels:            map[string]string{workspace.LoginActionLabel: string(control.LogIn)},
		Annotations:       map[string]string{control.LoginHostAnnotation: "ghes.example.com"},
	}}
	scopes := []string{"repo", "read:org", "gist", "workflow"}

	if got := control.ViewLogin(github, nil, nil, nil); got.State != control.LoginNone || got.Host != "github.com" || got.Account != "" || !slices.Equal(got.Scopes, scopes) {
		t.Fatalf("never linked = %+v, want none at github.com with its scopes", got)
	}
	linked := claim(control.LoginOutcome{State: control.LoginLoggedIn, Account: "octo", Host: "ghes.example.com"})
	if got := control.ViewLogin(github, linked, nil, nil); got.State != control.LoginLoggedIn || got.Account != "octo" || got.Host != "ghes.example.com" {
		t.Fatalf("linked = %+v, want loggedIn as octo at ghes.example.com", got)
	}
	live := &login.Status{State: login.Pending, URL: "https://ghes.example.com/login/device", UserCode: "4F2A-9C1B"}
	if got := control.ViewLogin(github, nil, job, live); got.State != control.LoginPending || got.UserCode != "4F2A-9C1B" || got.Host != "ghes.example.com" {
		t.Fatalf("waiting = %+v, want pending with the device code at the Job's host", got)
	}
	done := &login.Status{State: login.LoggedIn, UserCode: "4F2A-9C1B", Account: "octo"}
	if got := control.ViewLogin(github, nil, job, done); got.UserCode != "" || got.URL != "" {
		t.Fatalf("settled = %+v, want no device code once the sign-in ended", got)
	}
	unlinked := claim(control.LoginOutcome{State: control.LoginNone})
	if got := control.ViewLogin(github, unlinked, nil, nil); got.Account != "" || got.Host != "github.com" {
		t.Fatalf("unlinked = %+v, want no account, at the default host", got)
	}
	forged := claim(control.LoginOutcome{State: control.LoginLoggedIn, Account: "octo\nevil", Host: "https://evil.example"})
	if got := control.ViewLogin(github, forged, nil, nil); got.Account != "" || got.Host != "github.com" {
		t.Fatalf("a record that isn't a username and host = %+v, want neither shown", got)
	}
}

func TestTheLoginInitMovesAWorkspacesOwnForgeConfigToAnEmptySharedDirectory(t *testing.T) {
	sb := create(t, withLogins(newConfig(t)), control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	write := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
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
	for _, dir := range []string{filepath.Join(volume, "github"), filepath.Join(home, ".config/gh"), filepath.Join(volume, "gitlab"), filepath.Join(home, ".config/glab-cli")} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Fatalf("%s = %v, %v; want a directory the workspace user made", dir, info, err)
		}
	}

	volume, home = t.TempDir(), t.TempDir()
	write(filepath.Join(home, ".config/gh/hosts.yml"), "github.com: own")
	runLoginInit(t, sb, volume, home)
	if got := read(filepath.Join(volume, "github/hosts.yml")); got != "github.com: own" {
		t.Fatalf("shared hosts.yml = %q, want the workspace's own gh login moved in", got)
	}

	other := t.TempDir()
	write(filepath.Join(other, ".config/gh/hosts.yml"), "github.com: stale")
	runLoginInit(t, sb, volume, other)
	if got := read(filepath.Join(volume, "github/hosts.yml")); got != "github.com: own" {
		t.Fatalf("shared hosts.yml = %q, want the shared login kept over another workspace's copy", got)
	}
}
