package sandbox_test

import (
	"context"
	"net/netip"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	kubefake "k8s.io/client-go/kubernetes/fake"

	"github.com/Harville-Labs/hatch/internal/sandbox"
)

func loginJobPod(name, job string, uid types.UID, phase corev1.PodPhase, ip string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: namespace,
			Labels:          map[string]string{batchv1.JobNameLabel: job},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job, UID: uid, Controller: new(true)}},
		},
		Status: corev1.PodStatus{Phase: phase, PodIP: ip},
	}
}

func TestLoginPodIPIsTheRunningPodTheJobControls(t *testing.T) {
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "hatch-login-ada-claude", Namespace: namespace, UID: "uid-new"}}
	kube := kubefake.NewClientset(
		loginJobPod("old", job.Name, "uid-old", corev1.PodRunning, "10.0.0.1"),
		loginJobPod("starting", job.Name, "uid-new", corev1.PodPending, ""),
	)
	pods := sandbox.NewLoginPods(kube, namespace)
	if ip, err := pods.PodIP(context.Background(), job); err != nil || ip.IsValid() {
		t.Fatalf("PodIP = %v, %v; want none: the running pod is an earlier Job's", ip, err)
	}
	if _, err := kube.CoreV1().Pods(namespace).Create(context.Background(), loginJobPod("running", job.Name, "uid-new", corev1.PodRunning, "10.0.0.2"), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if ip, err := pods.PodIP(context.Background(), job); err != nil || ip != netip.MustParseAddr("10.0.0.2") {
		t.Fatalf("PodIP = %v, %v; want 10.0.0.2", ip, err)
	}
}

func TestLoginRecordAnnotatesTheClaimAndKeepsTheRest(t *testing.T) {
	claim := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "hatch-login-ada", Namespace: namespace, Annotations: map[string]string{"other": "kept"}}}
	kube := kubefake.NewClientset(claim)
	pods := sandbox.NewLoginPods(kube, namespace)
	if err := pods.Record(context.Background(), "hatch-login-ada", map[string]string{"hatch.harville.dev/login-claude": "loggedIn"}); err != nil {
		t.Fatal(err)
	}
	got, err := pods.Claim(context.Background(), "hatch-login-ada")
	if err != nil || got.Annotations["hatch.harville.dev/login-claude"] != "loggedIn" || got.Annotations["other"] != "kept" {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	if missing, err := pods.Claim(context.Background(), "hatch-login-bob"); missing != nil || err != nil {
		t.Fatalf("a missing claim = %v, %v; want nil", missing, err)
	}
	if err := pods.DeleteJob(context.Background(), &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "gone"}}); err != nil {
		t.Fatalf("deleting a missing job: %v", err)
	}
}
