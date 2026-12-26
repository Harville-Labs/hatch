package sandbox

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	batchclient "k8s.io/client-go/kubernetes/typed/batch/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	logLines    = 40
	logBytes    = 16 << 10
	pollEvery   = time.Second
	pollTimeout = 10 * time.Second
)

// Builds reads and writes the image build Jobs of the hatch API and reads
// their pods' logs and results. It makes no ownership or quota decisions.
type Builds struct {
	jobClient
}

func NewBuilds(clientset kubernetes.Interface, namespace string) *Builds {
	return &Builds{jobClient{jobs: clientset.BatchV1().Jobs(namespace), pods: clientset.CoreV1().Pods(namespace), kind: "build"}}
}

func (b *Builds) Owned(ctx context.Context, owner workspace.Name) ([]batchv1.Job, error) {
	jobs, err := b.list(ctx, labels.Set{workspace.BuildLabel: "true", workspace.OwnerLabel: string(owner)})
	if err != nil {
		return nil, fmt.Errorf("list builds of %s: %w", owner, err)
	}
	return jobs, nil
}

// All lists every User's builds that Kubernetes still keeps.
func (b *Builds) All(ctx context.Context) ([]batchv1.Job, error) {
	jobs, err := b.list(ctx, labels.Set{workspace.BuildLabel: "true"})
	if err != nil {
		return nil, fmt.Errorf("list builds: %w", err)
	}
	return jobs, nil
}

func (b *Builds) list(ctx context.Context, set labels.Set) ([]batchv1.Job, error) {
	list, err := b.jobs.List(ctx, metav1.ListOptions{LabelSelector: labels.SelectorFromSet(set).String()})
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}

// Get returns nil when no Job has the name.
func (b *Builds) Get(ctx context.Context, name string) (*batchv1.Job, error) {
	return b.get(ctx, name)
}

func (b *Builds) Create(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error) {
	created, err := b.jobs.Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("create build job: %w", err)
	}
	return created, nil
}

// Await polls the Job until done accepts it, or ctx ends.
func (b *Builds) Await(ctx context.Context, name string, done func(*batchv1.Job) bool) error {
	return b.await(ctx, name, done)
}

// Output reads the build pod's push result and the end of each started
// container's log, build first.
func (b *Builds) Output(ctx context.Context, job *batchv1.Job) (control.BuildOutput, error) {
	pods, err := b.podsOf(ctx, job)
	if err != nil || len(pods) == 0 {
		return control.BuildOutput{}, err
	}
	pod := slices.MaxFunc(pods, func(a, b corev1.Pod) int { return a.CreationTimestamp.Compare(b.CreationTimestamp.Time) })
	var out control.BuildOutput
	var logs []string
	for _, s := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		if s.State.Running == nil && s.State.Terminated == nil {
			continue
		}
		if s.Name == control.PushContainer && s.State.Terminated != nil {
			out.Pushed = s.State.Terminated.Message
		}
		tail, bytes := int64(logLines), int64(logBytes)
		raw, err := b.pods.GetLogs(pod.Name, &corev1.PodLogOptions{Container: s.Name, TailLines: &tail, LimitBytes: &bytes}).DoRaw(ctx)
		if err != nil {
			return control.BuildOutput{}, fmt.Errorf("read the %s log of build %s: %w", s.Name, job.Name, err)
		}
		logs = append(logs, strings.TrimRight(string(raw), "\n"))
	}
	out.Log = strings.Join(logs, "\n")
	return out, nil
}

type jobClient struct {
	jobs batchclient.JobInterface
	pods coreclient.PodInterface
	kind string
}

func (c jobClient) get(ctx context.Context, name string) (*batchv1.Job, error) {
	job, err := c.jobs.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get %s %s: %w", c.kind, name, err)
	}
	return job, nil
}

func (c jobClient) await(ctx context.Context, name string, done func(*batchv1.Job) bool) error {
	return wait.PollUntilContextCancel(ctx, pollEvery, true, func(ctx context.Context) (bool, error) {
		ctx, cancel := pollContext(ctx)
		defer cancel()
		job, err := c.get(ctx, name)
		if err != nil || job == nil {
			return false, err
		}
		return done(job), nil
	})
}

func pollContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), pollTimeout)
}

func (c jobClient) podsOf(ctx context.Context, job *batchv1.Job) ([]corev1.Pod, error) {
	list, err := c.pods.List(ctx, metav1.ListOptions{LabelSelector: labels.SelectorFromSet(labels.Set{batchv1.JobNameLabel: job.Name}).String()})
	if err != nil {
		return nil, fmt.Errorf("list pods of %s %s: %w", c.kind, job.Name, err)
	}
	return list.Items, nil
}
