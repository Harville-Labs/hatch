package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const replaceWait = 30 * time.Second

// LoginPods reads and writes the hatch API's login Jobs, finds their pods,
// and records a login's outcome on its User's login claim. It makes no
// ownership decisions.
type LoginPods struct {
	jobClient
	volumes coreclient.PersistentVolumeClaimInterface
}

func NewLoginPods(clientset kubernetes.Interface, namespace string) *LoginPods {
	return &LoginPods{
		jobClient: jobClient{jobs: clientset.BatchV1().Jobs(namespace), pods: clientset.CoreV1().Pods(namespace), kind: "login job"},
		volumes:   clientset.CoreV1().PersistentVolumeClaims(namespace),
	}
}

// Job returns nil when no Job has the name.
func (l *LoginPods) Job(ctx context.Context, name string) (*batchv1.Job, error) {
	return l.get(ctx, name)
}

// CreateJob creates job, waiting out a deleted Job of the same name that
// Kubernetes hasn't removed yet.
func (l *LoginPods) CreateJob(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error) {
	var created *batchv1.Job
	ctx, cancel := context.WithTimeout(ctx, replaceWait)
	defer cancel()
	err := wait.PollUntilContextCancel(ctx, pollEvery, true, func(ctx context.Context) (bool, error) {
		ctx, cancel := pollContext(ctx)
		defer cancel()
		var err error
		created, err = l.jobs.Create(ctx, job, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			return false, nil
		}
		return err == nil, err
	})
	if err != nil {
		return nil, fmt.Errorf("create login job %s: %w", job.Name, err)
	}
	return created, nil
}

// DeleteJob deletes job and, in the background, its pod. It deletes only that
// Job, not a newer one of the same name.
func (l *LoginPods) DeleteJob(ctx context.Context, job *batchv1.Job) error {
	background := metav1.DeletePropagationBackground
	err := l.jobs.Delete(ctx, job.Name, metav1.DeleteOptions{PropagationPolicy: &background, Preconditions: &metav1.Preconditions{UID: &job.UID}})
	if err != nil && !apierrors.IsNotFound(err) && !apierrors.IsConflict(err) {
		return fmt.Errorf("delete login job %s: %w", job.Name, err)
	}
	return nil
}

// AwaitJob polls the Job until done accepts it, or ctx ends.
func (l *LoginPods) AwaitJob(ctx context.Context, name string, done func(*batchv1.Job) bool) error {
	return l.await(ctx, name, done)
}

// PodIP is the IP of the running pod job controls, and invalid when it has none.
func (l *LoginPods) PodIP(ctx context.Context, job *batchv1.Job) (netip.Addr, error) {
	pods, err := l.podsOf(ctx, job)
	if err != nil {
		return netip.Addr{}, err
	}
	for _, pod := range pods {
		owner := metav1.GetControllerOf(&pod)
		if owner == nil || owner.UID != job.UID || pod.Status.Phase != corev1.PodRunning || pod.DeletionTimestamp != nil {
			continue
		}
		if addr, err := netip.ParseAddr(pod.Status.PodIP); err == nil {
			return addr, nil
		}
	}
	return netip.Addr{}, nil
}

// Message is the termination message of the container of job's newest pod
// that ended, or "" when none has.
func (l *LoginPods) Message(ctx context.Context, job *batchv1.Job) (string, error) {
	pods, err := l.podsOf(ctx, job)
	if err != nil {
		return "", err
	}
	var newest *corev1.Pod
	for i, pod := range pods {
		owner := metav1.GetControllerOf(&pod)
		if owner != nil && owner.UID == job.UID && (newest == nil || pod.CreationTimestamp.After(newest.CreationTimestamp.Time)) {
			newest = &pods[i]
		}
	}
	if newest == nil {
		return "", nil
	}
	for _, s := range newest.Status.ContainerStatuses {
		if s.State.Terminated != nil {
			return s.State.Terminated.Message, nil
		}
	}
	return "", nil
}

// Claim returns nil when no claim has the name.
func (l *LoginPods) Claim(ctx context.Context, name string) (*corev1.PersistentVolumeClaim, error) {
	claim, err := l.volumes.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get login claim %s: %w", name, err)
	}
	return claim, nil
}

// Record sets annotations on the claim, and changes nothing else.
func (l *LoginPods) Record(ctx context.Context, claim string, annotations map[string]string) error {
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": annotations}})
	if err != nil {
		return err
	}
	if _, err := l.volumes.Patch(ctx, claim, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("record the login on claim %s: %w", claim, err)
	}
	return nil
}
