package control_test

import (
	"errors"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

const (
	base   = "ghcr.io/harville-labs/hatch/workspace"
	digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func TestParseBuildRefusesADockerfileNotBuiltOnTheBase(t *testing.T) {
	c := newConfig(t)
	tests := []struct {
		name, dockerfile string
		want             error
	}{
		{"a tag of the base", "FROM " + base + ":latest\nRUN apt-get install -y jq", nil},
		{"a digest of the base", "FROM " + base + "@" + digest, nil},
		{"the base without a tag", "FROM " + base, nil},
		{"a platform flag", "FROM --platform=linux/amd64 " + base + ":latest", nil},
		{"through a named stage", "FROM " + base + ":latest AS Env\nRUN true\nFROM env\nRUN true", nil},
		{"a builder stage from another image", "FROM golang:1 AS build\nRUN go build\nFROM " + base + ":latest\nCOPY --from=build /out /usr/local/bin", nil},
		{"a lowercase from", "from " + base + ":latest", nil},
		{"another image", "FROM docker.io/library/alpine:3", control.ErrNotFromBase},
		{"the base first, another image last", "FROM " + base + ":latest\nFROM alpine:3", control.ErrNotFromBase},
		{"a stage named like the base's later use", "FROM alpine AS base\nFROM " + base + ":latest\nFROM base", control.ErrNotFromBase},
		{"a repository sharing the base's prefix", "FROM " + base + "-evil:latest", control.ErrNotFromBase},
		{"a path below the base", "FROM " + base + ":x/y", control.ErrNotFromBase},
		{"a variable", "ARG BASE=" + base + ":latest\nFROM $BASE", control.ErrNotFromBase},
		{"a variable tag", "ARG TAG=main\nFROM " + base + ":${TAG}", control.ErrNotFromBase},
		{"scratch", "FROM scratch", control.ErrNotFromBase},
		{"a syntax directive", "# syntax=docker.io/evil/frontend\nFROM " + base + ":latest", control.ErrSyntaxDirective},
		{"no FROM", "RUN true", control.ErrBadDockerfile},
		{"empty", "", control.ErrBadDockerfile},
		{"too large", "FROM " + base + ":latest\n" + strings.Repeat("#", control.MaxDockerfile), control.ErrDockerfileSize},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.ParseBuild("ada", control.BuildInput{Dockerfile: tt.dockerfile})
			if !errors.Is(err, tt.want) {
				t.Fatalf("ParseBuild error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestParseBuildPushesToTheOwnersRepositoryTaggedByContent(t *testing.T) {
	c := newConfig(t)
	in := control.BuildInput{Dockerfile: "FROM " + base + ":latest"}
	a, err := c.ParseBuild("ada", in)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := c.ParseBuild("ada", in)
	other, _ := c.ParseBuild("ada", control.BuildInput{Dockerfile: in.Dockerfile + "\nRUN true"})
	if !strings.HasPrefix(a.Image, "registry.example.com/hatch/built/ada:") || len(a.Image) != len("registry.example.com/hatch/built/ada:")+12 {
		t.Fatalf("image = %q, want the build repository's ada path tagged <12 hex>", a.Image)
	}
	bob, _ := c.ParseBuild("bob", in)
	if !strings.HasPrefix(bob.Image, "registry.example.com/hatch/built/bob:") {
		t.Fatalf("bob's image = %q, want it under bob's own path", bob.Image)
	}
	if a.Image != again.Image || a.Image == other.Image {
		t.Fatalf("tags %q, %q, %q: the same Dockerfile must get the same tag and another one a new tag", a.Image, again.Image, other.Image)
	}
}

func TestParseBuildContext(t *testing.T) {
	c := newConfig(t)
	tests := []struct {
		name string
		in   control.BuildContext
		want string
		err  error
	}{
		{"a repository", control.BuildContext{URL: "https://github.com/example/app.git"}, "https://github.com/example/app.git", nil},
		{"a ref and path", control.BuildContext{URL: "https://github.com/example/app.git", Ref: "v1.2", Path: ".hatch/env"}, "https://github.com/example/app.git#v1.2:.hatch/env", nil},
		{"a path alone", control.BuildContext{URL: "https://github.com/example/app.git", Path: "env"}, "https://github.com/example/app.git#:env", nil},
		{"plain http", control.BuildContext{URL: "http://github.com/example/app.git"}, "", control.ErrBuildContext},
		{"ssh", control.BuildContext{URL: "git@github.com:example/app.git"}, "", control.ErrBuildContext},
		{"credentials", control.BuildContext{URL: "https://token@github.com/example/app.git"}, "", control.ErrBuildContext},
		{"a fragment", control.BuildContext{URL: "https://github.com/example/app.git#main"}, "", control.ErrBuildContext},
		{"a ref with a colon", control.BuildContext{URL: "https://github.com/example/app.git", Ref: "main:x"}, "", control.ErrBuildContext},
		{"a path climbing out", control.BuildContext{URL: "https://github.com/example/app.git", Path: "../x"}, "", control.ErrBuildContext},
		{"an absolute path", control.BuildContext{URL: "https://github.com/example/app.git", Path: "/etc"}, "", control.ErrBuildContext},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := c.ParseBuild("ada", control.BuildInput{Dockerfile: "FROM " + base + ":latest", Context: &tt.in})
			if !errors.Is(err, tt.err) || err == nil && b.Context != tt.want {
				t.Fatalf("ParseBuild = %q, %v; want %q, %v", b.Context, err, tt.want, tt.err)
			}
		})
	}
}

func TestParseBuildRefusesWhenBuildsAreOff(t *testing.T) {
	c := newConfig(t)
	c.Images.BuildRepository = ""
	if _, err := c.ParseBuild("ada", control.BuildInput{Dockerfile: "FROM " + base + ":latest"}); !errors.Is(err, control.ErrBuildsOff) {
		t.Fatalf("ParseBuild error = %v, want ErrBuildsOff", err)
	}
}

func TestBuildJobIsIsolatedLikeAWorkspace(t *testing.T) {
	c := newConfig(t)
	b := control.Build{Dockerfile: "FROM x", Context: "https://example.com/a.git", Image: "registry.example.com/hatch/built:ada-1"}
	job := c.BuildJob("ada", b)
	pod := job.Spec.Template
	for _, labels := range []map[string]string{job.Labels, pod.Labels} {
		if labels["hatch.harville.dev/workspace"] != "true" || labels["hatch.harville.dev/build"] != "true" || labels["hatch.harville.dev/owner"] != "ada" {
			t.Fatalf("labels %v: a build needs the workspace, build and owner labels", labels)
		}
	}
	if pod.Spec.RuntimeClassName == nil || *pod.Spec.RuntimeClassName != "kata" {
		t.Fatalf("runtimeClassName = %v, want kata", pod.Spec.RuntimeClassName)
	}
	if pod.Spec.AutomountServiceAccountToken == nil || *pod.Spec.AutomountServiceAccountToken {
		t.Fatal("a build pod must not mount a ServiceAccount token")
	}
	if job.Spec.ActiveDeadlineSeconds == nil || job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 0 {
		t.Fatal("a build needs a deadline and no retries")
	}
	for _, ct := range append(pod.Spec.InitContainers, pod.Spec.Containers...) {
		if ct.Resources.Limits.Cpu().IsZero() || ct.Resources.Limits.Memory().IsZero() {
			t.Errorf("container %s has no cpu or memory limit", ct.Name)
		}
		if sc := ct.SecurityContext; sc == nil || sc.Privileged != nil && *sc.Privileged {
			t.Errorf("container %s must set a securityContext and not be privileged", ct.Name)
		}
		if env(ct, "HATCH_IMAGE") != b.Image || env(ct, "HATCH_CONTEXT") != b.Context || env(ct, "HATCH_DOCKERFILE") != b.Dockerfile {
			t.Errorf("container %s env = %v", ct.Name, ct.Env)
		}
		mountsSecret := false
		for _, m := range ct.VolumeMounts {
			mountsSecret = mountsSecret || m.Name == "push-secret"
		}
		if mountsSecret != (ct.Name == control.PushContainer) {
			t.Errorf("container %s: only the push container may mount the push secret", ct.Name)
		}
	}
	for _, v := range pod.Spec.Volumes {
		if v.Name == "push-secret" && v.Secret.SecretName != "hatch-push" {
			t.Errorf("push secret volume names %q, want hatch-push", v.Secret.SecretName)
		}
	}
}

func TestBuildJobReachesAnInsecureRegistryOnlyWhenAsked(t *testing.T) {
	c := newConfig(t)
	b := control.Build{Image: "registry.example.com/hatch/built:ada-1"}
	if job := c.BuildJob("ada", b); strings.Contains(strings.Join(job.Spec.Template.Spec.Containers[0].Args, " "), "--insecure") {
		t.Fatal("the push is insecure by default")
	}
	c.Builds.InsecureRegistry = true
	job := c.BuildJob("ada", b)
	if !strings.Contains(strings.Join(job.Spec.Template.Spec.Containers[0].Args, " "), "--insecure") ||
		env(job.Spec.Template.Spec.InitContainers[0], "HATCH_INSECURE_REGISTRY") != "registry.example.com" {
		t.Fatalf("an insecure registry needs crane --insecure and the registry host for BuildKit: %+v", job.Spec.Template.Spec)
	}
}

func env(ct corev1.Container, name string) string {
	for _, e := range ct.Env {
		if e.Name == name {
			return e.Value
		}
	}
	return ""
}

func TestViewBuild(t *testing.T) {
	job := func(conditions ...batchv1.JobCondition) *batchv1.Job {
		return &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{Name: "hatch-build-x", Annotations: map[string]string{control.BuildImageAnnotation: "registry.example.com:5000/built:ada-1"}},
			Status:     batchv1.JobStatus{Conditions: conditions},
		}
	}
	complete := batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}
	failed := batchv1.JobCondition{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "DeadlineExceeded", Message: "Job was active longer than specified deadline"}
	pinned := "registry.example.com:5000/built@" + digest
	tests := []struct {
		name   string
		job    *batchv1.Job
		pushed string
		state  string
		image  string
	}{
		{"running", job(), "", control.BuildRunning, ""},
		{"failed", job(failed), "", control.BuildFailed, ""},
		{"succeeded", job(complete), pinned + "\n", control.BuildSucceeded, pinned},
		{"succeeded without a digest", job(complete), "", control.BuildFailed, ""},
		{"pushed elsewhere", job(complete), "registry.example.com:5000/other@" + digest, control.BuildFailed, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := control.ViewBuild(tt.job, control.BuildOutput{Pushed: tt.pushed, Log: "log"})
			if v.State != tt.state || v.Image != tt.image || v.Log != "log" || v.Build != "hatch-build-x" {
				t.Fatalf("ViewBuild = %+v, want state %s image %q", v, tt.state, tt.image)
			}
			if control.JobFinished(tt.job) == (tt.state == control.BuildRunning) {
				t.Fatalf("JobFinished = %v for state %s", tt.state != control.BuildRunning, tt.state)
			}
		})
	}
}

func TestABuiltImageIsAllowedAndPulledWithThePushSecret(t *testing.T) {
	c := newConfig(t)
	built := "registry.example.com/hatch/built/ada@" + digest
	in, err := c.ParseCreate("ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: built}})
	if err != nil {
		t.Fatalf("a built image is refused: %v", err)
	}
	sb := c.Render("ada", in, now)
	if got := sb.Spec.PodTemplate.Spec.ImagePullSecrets; len(got) != 1 || got[0].Name != "hatch-push" {
		t.Fatalf("imagePullSecrets = %v, want hatch-push", got)
	}

	plain, err := c.ParseCreate("ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: base + ":latest"}})
	if err != nil {
		t.Fatal(err)
	}
	sb = c.Render("ada", plain, now)
	if len(sb.Spec.PodTemplate.Spec.ImagePullSecrets) != 0 {
		t.Fatal("a workspace on an allowed image got the push secret")
	}
	u, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Image: built})
	if err != nil {
		t.Fatal(err)
	}
	twice := c.Apply(c.Apply(sb, u, now), u, now)
	if got := twice.Spec.PodTemplate.Spec.ImagePullSecrets; len(got) != 1 || got[0].Name != "hatch-push" {
		t.Fatalf("after updating to a built image twice, imagePullSecrets = %v, want hatch-push once", got)
	}
}

func TestOnlyTheCallersOwnBuildsPinnedByDigestAreAllowed(t *testing.T) {
	c := newConfig(t)
	bob, err := c.ParseBuild("bob", control.BuildInput{Dockerfile: "FROM " + base + ":latest\nRUN apt-get install -y jq"})
	if err != nil {
		t.Fatal(err)
	}
	refused := []struct{ name, image string }{
		{"another User's build by tag", bob.Image},
		{"another User's build by digest", "registry.example.com/hatch/built/bob@" + digest},
		{"the caller's own build by tag", "registry.example.com/hatch/built/ada:0123456789ab"},
		{"the build repository itself", "registry.example.com/hatch/built@" + digest},
		{"the build repository by a legacy tag", "registry.example.com/hatch/built:bob-0123456789ab"},
		{"a path that only starts with the caller's name", "registry.example.com/hatch/built/ada-evil@" + digest},
		{"a path below the caller's", "registry.example.com/hatch/built/ada/x@" + digest},
		{"a repository that only starts with the build repository", "registry.example.com/hatch/built-evil/ada@" + digest},
		{"a malformed digest", "registry.example.com/hatch/built/ada@sha256:abc"},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := c.ParseCreate("ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: tt.image}}); !errors.Is(err, control.ErrImageNotAllowed) {
				t.Errorf("ParseCreate(%s) error = %v, want ErrImageNotAllowed", tt.image, err)
			}
			if _, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Image: tt.image}); !errors.Is(err, control.ErrImageNotAllowed) {
				t.Errorf("ParseUpdate(%s) error = %v, want ErrImageNotAllowed", tt.image, err)
			}
		})
	}
}
