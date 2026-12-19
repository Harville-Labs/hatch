package control_test

import (
	"bytes"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	extensionsv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
)

const (
	repo  = "ghcr.io/harville-labs/hatch/"
	built = "registry.example.com/hatch/built/ada@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// releaseConfig is the test config with the chart template pinned to tag, as
// a release's chart is.
func releaseConfig(t *testing.T, tag string) control.Config {
	t.Helper()
	template := bytes.ReplaceAll(chartTemplate(t), []byte(":latest"), []byte(":"+tag))
	c, err := control.ParseConfig([]byte(settings), template, chartBuild(t))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func images(sb *agentsv1beta1.Sandbox) map[string]string {
	got := map[string]string{}
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		got[ct.Name] = ct.Image
	}
	return got
}

func withDocker(image string) hatchv1alpha1.WorkspaceSettings {
	return hatchv1alpha1.WorkspaceSettings{Image: image, Docker: true, Desktop: true}
}

func TestAWorkspaceFollowsTheDefaultOnlyWhenCreatedWithoutAnImage(t *testing.T) {
	c := releaseConfig(t, "v0.1.8")
	tests := []struct {
		name, image string
		want        bool
	}{
		{"no image", "", true},
		{"default", control.ImageDefault, true},
		{"the default's own image, named", repo + "workspace:v0.1.8", false},
		{"another release", repo + "workspace:v0.1.7", false},
		{"one of the caller's builds", built, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: withDocker(tt.image)})
			if got := c.FollowsDefault(sb); got != tt.want {
				t.Fatalf("FollowsDefault = %v, want %v", got, tt.want)
			}
			if next, changed := c.Follow(sb); changed {
				t.Fatalf("Follow changed a new workspace's images to %v", images(next))
			}
		})
	}
}

func TestUpdatingTheImagePinsItAndDefaultFollowsAgain(t *testing.T) {
	c := releaseConfig(t, "v0.1.8")
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: withDocker("")})

	pin, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Image: repo + "workspace:v0.1.7"})
	if err != nil {
		t.Fatal(err)
	}
	pinned := c.Apply(sb, pin, now)
	if c.FollowsDefault(pinned) || images(pinned)[control.Container] != repo+"workspace:v0.1.7" {
		t.Fatalf("after a pin: follows %v with %v", c.FollowsDefault(pinned), images(pinned))
	}

	back, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Image: control.ImageDefault})
	if err != nil {
		t.Fatal(err)
	}
	followed := c.Apply(pinned, back, now)
	want := map[string]string{"workspace": repo + "workspace:v0.1.8", "docker": repo + "docker:v0.1.8", "desktop": repo + "desktop:v0.1.8"}
	if !c.FollowsDefault(followed) || !equalMaps(images(followed), want) {
		t.Fatalf("after default: follows %v with %v, want %v", c.FollowsDefault(followed), images(followed), want)
	}
}

func TestANewReleaseMovesEveryContainerOfAFollowingWorkspace(t *testing.T) {
	old, next := releaseConfig(t, "v0.1.4"), releaseConfig(t, "v0.1.8")
	following := create(t, old, control.CreateInput{Name: "dev", WorkspaceSettings: withDocker("")})
	pinned := create(t, old, control.CreateInput{Name: "pinned", WorkspaceSettings: withDocker(repo + "workspace:v0.1.4")})

	moved, changed := next.Follow(following)
	want := map[string]string{"workspace": repo + "workspace:v0.1.8", "docker": repo + "docker:v0.1.8", "desktop": repo + "desktop:v0.1.8"}
	if !changed || !equalMaps(images(moved), want) {
		t.Fatalf("Follow = %v (changed %v), want %v", images(moved), changed, want)
	}
	if !next.View(following).UpdatePending || next.View(moved).UpdatePending {
		t.Fatal("a following workspace on old images must report an update pending until Follow saves the new ones")
	}
	if _, again := next.Follow(moved); again {
		t.Fatal("Follow changed a workspace already on the default, so every pass would write it")
	}
	if kept, changed := next.Follow(pinned); changed || !equalMaps(images(kept), images(pinned)) {
		t.Fatalf("Follow moved a pinned workspace to %v", images(kept))
	}
}

func TestAWorkspaceFromBeforeThePolicyFollowsWhenItRunsAReleaseOfTheDefault(t *testing.T) {
	c := releaseConfig(t, "v0.1.8")
	tests := []struct {
		name, image string
		want        bool
	}{
		{"an older release", repo + "workspace:v0.1.4", true},
		{"the current release", repo + "workspace:v0.1.8", true},
		{"a release candidate", repo + "workspace:v0.1.8-rc.1", false},
		{"latest", repo + "workspace:latest", false},
		{"a commit build", repo + "workspace:sha-8833b63", false},
		{"another image", "docker.io/library/debian:13", false},
		{"one of the caller's builds", built, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: withDocker(tt.image)})
			delete(sb.Annotations, control.ImageAnnotation)
			if got := c.FollowsDefault(sb); got != tt.want {
				t.Fatalf("FollowsDefault = %v, want %v", got, tt.want)
			}
			next, changed := c.Follow(sb)
			if !changed {
				t.Fatal("Follow left the policy unrecorded, so the guess would run on every pass")
			}
			if got := c.FollowsDefault(next); got != tt.want {
				t.Fatalf("after Follow, FollowsDefault = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAWarmPoolWorkspaceNeverFollows(t *testing.T) {
	c := releaseConfig(t, "v0.1.8")
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: withDocker(repo + "workspace:v0.1.4")})
	delete(sb.Annotations, control.ImageAnnotation)
	sb.Labels[extensionsv1beta1.SandboxIDLabel] = "abc"
	if c.FollowsDefault(sb) {
		t.Fatal("a warm pool workspace follows the default, but its pool sets its image")
	}
	if _, changed := c.Follow(sb); changed {
		t.Fatal("Follow changed a warm pool workspace")
	}
}

func TestARunningPodIsOutdatedOnlyWhenAnImageDiffers(t *testing.T) {
	spec := func(images ...string) corev1.PodSpec {
		var s corev1.PodSpec
		for i, name := range []string{"workspace", "docker"} {
			if i < len(images) {
				s.Containers = append(s.Containers, corev1.Container{Name: name, Image: images[i]})
			}
		}
		return s
	}
	template := spec(repo+"workspace:v0.1.8", repo+"docker:v0.1.8")
	tests := []struct {
		name string
		pod  corev1.PodSpec
		want bool
	}{
		{"the same images", spec(repo+"workspace:v0.1.8", repo+"docker:v0.1.8"), false},
		{"an older workspace image", spec(repo+"workspace:v0.1.4", repo+"docker:v0.1.8"), true},
		{"an older sidecar", spec(repo+"workspace:v0.1.8", repo+"docker:v0.1.4"), true},
		{"a tag a webhook pinned by digest", spec(repo+"workspace:v0.1.8@sha256:abc", repo+"docker:v0.1.8"), false},
		{"no such container", spec(repo + "workspace:v0.1.8"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := control.Outdated(template, tt.pod); got != tt.want {
				t.Fatalf("Outdated = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTheViewReportsAnOutdatedPodOnlyWhileRunning(t *testing.T) {
	c := releaseConfig(t, "v0.1.8")
	sb := create(t, c, control.CreateInput{Name: "dev"})
	sb.Annotations[idle.UpdatePendingAnnotation] = idle.Yes
	if c.View(sb).UpdatePending {
		t.Fatal("a starting workspace reports its last pod's pending update")
	}
	sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionReady), Status: metav1.ConditionTrue}}
	if w := c.View(sb); !w.UpdatePending || !w.FollowsDefault {
		t.Fatalf("view = %+v, want a following workspace with an update pending", w)
	}
}

func equalMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
