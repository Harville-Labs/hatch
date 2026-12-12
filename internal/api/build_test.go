package api_test

import (
	"context"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

const dockerfile = "FROM ghcr.io/harville-labs/hatch/workspace:latest\nRUN apt-get install -y jq"

// nameGenerated makes the fake clientset fill generateName, as the API server does.
func nameGenerated(h *harness) {
	n := 0
	h.kube.PrependReactor("create", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		job := action.(k8stesting.CreateAction).GetObject().(*batchv1.Job)
		if job.Name == "" {
			n++
			job.Name = job.GenerateName + string(rune('a'+n))
		}
		return false, nil, nil
	})
}

// finish marks the build Job complete, with a pod whose push container wrote pushed.
func finish(t *testing.T, h *harness, name, pushed string) {
	t.Helper()
	ctx := context.Background()
	job, err := h.kube.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if _, err := h.kube.BatchV1().Jobs(namespace).UpdateStatus(ctx, job, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name + "-pod", Labels: map[string]string{batchv1.JobNameLabel: name}},
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{{Name: "buildkit", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{}}}},
			ContainerStatuses:     []corev1.ContainerStatus{{Name: "push", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: pushed}}}},
		},
	}
	if _, err := h.kube.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildImageRunsOneBuildPerUserAndReportsThePinnedImage(t *testing.T) {
	h := newHarness(t)
	nameGenerated(h)
	ada := h.connect(t, "ada")

	started := mustCall(t, ada, "build_image", map[string]any{"dockerfile": dockerfile})
	name, _ := started["build"].(string)
	if started["state"] != "running" || name == "" {
		t.Fatalf("build_image = %v, want a running build", started)
	}
	job, err := h.kube.BatchV1().Jobs(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if job.Labels["hatch.harville.dev/owner"] != "ada" || job.Spec.Template.Labels["hatch.harville.dev/workspace"] != "true" {
		t.Fatalf("build Job labels %v, pod labels %v", job.Labels, job.Spec.Template.Labels)
	}

	if _, errText := call(t, ada, "build_image", map[string]any{"dockerfile": dockerfile}); !strings.Contains(errText, "one at a time") {
		t.Fatalf("a second concurrent build: %q, want it refused", errText)
	}
	if _, errText := call(t, h.connect(t, "bob"), "build_status", map[string]any{"build": name}); !strings.Contains(errText, "no build with that name") {
		t.Fatalf("bob reads ada's build: %q, want not found", errText)
	}

	pinned := "registry.example.com/built/ada@sha256:" + strings.Repeat("ab", 32)
	finish(t, h, name, pinned+"\n")
	done := mustCall(t, ada, "build_status", map[string]any{"build": name})
	if done["state"] != "succeeded" || done["image"] != pinned || !strings.Contains(done["log"].(string), "fake logs") {
		t.Fatalf("build_status = %v, want succeeded with %s and the log", done, pinned)
	}
	mustCall(t, ada, "create_workspace", map[string]any{"name": "built", "image": pinned})
	if _, errText := call(t, h.connect(t, "bob"), "create_workspace", map[string]any{"name": "stolen", "image": pinned}); !strings.Contains(errText, "not in the chart's images.allowed") {
		t.Fatalf("bob creates a workspace on ada's build: %q, want it refused", errText)
	}
	if next := mustCall(t, ada, "build_image", map[string]any{"dockerfile": dockerfile + "\nRUN true"}); next["state"] != "running" {
		t.Fatalf("a build after the first finished: %v", next)
	}
}

func TestBuildImageRefusesADockerfileNotOnTheBase(t *testing.T) {
	h := newHarness(t)
	_, errText := call(t, h.connect(t, "ada"), "build_image", map[string]any{"dockerfile": "FROM alpine:3\nRUN apk add jq"})
	if !strings.Contains(errText, "must start FROM the hatch workspace base image") {
		t.Fatalf("build_image FROM alpine: %q", errText)
	}
	jobs, err := h.kube.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	if err != nil || len(jobs.Items) != 0 {
		t.Fatalf("a refused build left jobs %v, %v", jobs, err)
	}
}
