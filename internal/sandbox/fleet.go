package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"
	extensionsclient "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned"
	extensionsv1 "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/typed/api/v1beta1"
	extensionsv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrExists      = errors.New("a Sandbox with that name already exists")
	ErrNoPool      = errors.New("no SandboxWarmPool with that name")
	ErrNoPod       = errors.New("its pod isn't running; wake_workspace starts it")
	ErrUnclaimed   = errors.New("the warm pool gave no workspace in time; it may be empty")
	claimPollEvery = 500 * time.Millisecond
)

// Fleet is the Kubernetes side of the hatch API: it reads and writes the
// Sandboxes and SandboxClaims the API manages. It makes no ownership or quota
// decisions; the caller does.
type Fleet struct {
	*Client
	pods      corev1client.PodInterface
	nodes     corev1client.NodeInterface
	secrets   corev1client.SecretInterface
	volumes   corev1client.PersistentVolumeClaimInterface
	claims    extensionsv1.SandboxClaimInterface
	pools     extensionsv1.SandboxWarmPoolInterface
	templates extensionsv1.SandboxTemplateInterface
}

func NewFleet(clientset versioned.Interface, extensions extensionsclient.Interface, users dynamic.Interface, kube kubernetes.Interface, namespace string) *Fleet {
	x := extensions.ExtensionsV1beta1()
	return &Fleet{
		Client:    New(clientset, users, namespace),
		pods:      kube.CoreV1().Pods(namespace),
		nodes:     kube.CoreV1().Nodes(),
		secrets:   kube.CoreV1().Secrets(namespace),
		volumes:   kube.CoreV1().PersistentVolumeClaims(namespace),
		claims:    x.SandboxClaims(namespace),
		pools:     x.SandboxWarmPools(namespace),
		templates: x.SandboxTemplates(namespace),
	}
}

// CreateSecret creates a workspace's MCP key Secret.
func (f *Fleet) CreateSecret(ctx context.Context, secret *corev1.Secret) error {
	if _, err := f.secrets.Create(ctx, secret, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("create secret %s: %w", secret.Name, err)
	}
	return nil
}

// EnsureVolumeClaim creates claim unless a claim with its name exists, and
// leaves an existing one as it is.
func (f *Fleet) EnsureVolumeClaim(ctx context.Context, claim *corev1.PersistentVolumeClaim) error {
	_, err := f.volumes.Get(ctx, claim.Name, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get persistent volume claim %s: %w", claim.Name, err)
	}
	if _, err := f.volumes.Create(ctx, claim, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create persistent volume claim %s: %w", claim.Name, err)
	}
	return nil
}

// PodIP returns the IP of the running pod sb controls, read from the pod as
// the idler reads it, and ErrNoPod when none runs.
func (f *Fleet) PodIP(ctx context.Context, sb *agentsv1beta1.Sandbox) (netip.Addr, error) {
	pods, err := f.pods.List(ctx, metav1.ListOptions{})
	if err != nil {
		return netip.Addr{}, fmt.Errorf("list pods: %w", err)
	}
	pod, ok := runningPods(pods.Items)[sb.UID]
	if !ok {
		return netip.Addr{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNoPod)
	}
	return pod.ip, nil
}

// Workspaces lists every workspace, whoever owns it.
func (f *Fleet) Workspaces(ctx context.Context) ([]agentsv1beta1.Sandbox, error) {
	selector := labels.SelectorFromSet(labels.Set{workspace.Label: "true"}).String()
	list, err := f.sandboxes.List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	return list.Items, nil
}

func (f *Fleet) Owned(ctx context.Context, owner workspace.Name) ([]agentsv1beta1.Sandbox, error) {
	selector := labels.SelectorFromSet(labels.Set{workspace.Label: "true", workspace.OwnerLabel: string(owner)}).String()
	list, err := f.sandboxes.List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, fmt.Errorf("list workspaces of %s: %w", owner, err)
	}
	return list.Items, nil
}

// Get returns nil when no Sandbox has the name.
func (f *Fleet) Get(ctx context.Context, name workspace.Name) (*agentsv1beta1.Sandbox, error) {
	sb, err := f.sandboxes.Get(ctx, string(name), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get sandbox %s: %w", name, err)
	}
	return sb, nil
}

func (f *Fleet) Create(ctx context.Context, sb *agentsv1beta1.Sandbox) (*agentsv1beta1.Sandbox, error) {
	created, err := f.sandboxes.Create(ctx, sb, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil, fmt.Errorf("sandbox %s: %w", sb.Name, ErrExists)
	}
	if err != nil {
		return nil, fmt.Errorf("create sandbox %s: %w", sb.Name, err)
	}
	return created, nil
}

// Update writes sb back, failing with a conflict if it changed since it was read.
func (f *Fleet) Update(ctx context.Context, sb *agentsv1beta1.Sandbox) (*agentsv1beta1.Sandbox, error) {
	updated, err := f.sandboxes.Update(ctx, sb, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("update sandbox %s: %w", sb.Name, err)
	}
	return updated, nil
}

func (f *Fleet) SetMode(ctx context.Context, name workspace.Name, mode agentsv1beta1.SandboxOperatingMode) (*agentsv1beta1.Sandbox, error) {
	return setMode(ctx, f.sandboxes, string(name), mode)
}

// AwaitSandbox waits until done accepts the Sandbox, it is gone, or ctx ends.
func (f *Fleet) AwaitSandbox(ctx context.Context, name workspace.Name, done func(*agentsv1beta1.Sandbox) bool) error {
	return f.watch(ctx, name, func(sb *agentsv1beta1.Sandbox) (bool, error) {
		if sb == nil {
			return false, fmt.Errorf("workspace %s: %w", name, workspace.ErrNotFound)
		}
		return done(sb), nil
	})
}

// Delete removes the Sandbox, and the SandboxClaim it came from, if any:
// a claim left behind would make the pool hand out a replacement.
func (f *Fleet) Delete(ctx context.Context, sb *agentsv1beta1.Sandbox) error {
	if uid := sb.Labels[extensionsv1beta1.SandboxIDLabel]; uid != "" {
		claims, err := f.claims.List(ctx, metav1.ListOptions{})
		if err != nil {
			return fmt.Errorf("list sandbox claims: %w", err)
		}
		for _, claim := range claims.Items {
			if string(claim.UID) != uid {
				continue
			}
			if err := f.claims.Delete(ctx, claim.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				return fmt.Errorf("delete sandbox claim %s: %w", claim.Name, err)
			}
		}
	}
	err := f.sandboxes.Delete(ctx, sb.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &sb.UID}})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete sandbox %s: %w", sb.Name, err)
	}
	return nil
}

// Pool returns the blueprint a warm pool's workspaces are made from.
func (f *Fleet) Pool(ctx context.Context, name workspace.Name) (agentsv1beta1.SandboxBlueprint, error) {
	pool, err := f.pools.Get(ctx, string(name), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return agentsv1beta1.SandboxBlueprint{}, fmt.Errorf("%s: %w", name, ErrNoPool)
	}
	if err != nil {
		return agentsv1beta1.SandboxBlueprint{}, fmt.Errorf("get warm pool %s: %w", name, err)
	}
	template, err := f.templates.Get(ctx, pool.Spec.TemplateRef.Name, metav1.GetOptions{})
	if err != nil {
		return agentsv1beta1.SandboxBlueprint{}, fmt.Errorf("get sandbox template %s of warm pool %s: %w", pool.Spec.TemplateRef.Name, name, err)
	}
	return template.Spec.SandboxBlueprint, nil
}

// Claim creates claim, waits for the pool to bind a Sandbox to it, and labels
// that Sandbox as a workspace of the claim's owner so the gateway routes to it.
// If any step after the create fails, the claim is deleted, and its Sandbox
// with it: an unlabeled claimed Sandbox counts against no quota.
func (f *Fleet) Claim(ctx context.Context, claim *extensionsv1beta1.SandboxClaim) (*agentsv1beta1.Sandbox, error) {
	created, err := f.claims.Create(ctx, claim, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("create sandbox claim: %w", err)
	}
	sb, err := f.bindAndLabel(ctx, created)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if derr := f.claims.Delete(cleanup, created.Name, metav1.DeleteOptions{}); derr != nil && !apierrors.IsNotFound(derr) {
			return nil, errors.Join(err, fmt.Errorf("delete sandbox claim %s: %w", created.Name, derr))
		}
		return nil, err
	}
	return sb, nil
}

func (f *Fleet) bindAndLabel(ctx context.Context, claim *extensionsv1beta1.SandboxClaim) (*agentsv1beta1.Sandbox, error) {
	var bound string
	err := wait.PollUntilContextCancel(ctx, claimPollEvery, true, func(ctx context.Context) (bool, error) {
		c, err := f.claims.Get(ctx, claim.Name, metav1.GetOptions{})
		if err != nil {
			return false, fmt.Errorf("get sandbox claim %s: %w", claim.Name, err)
		}
		bound = c.Status.SandboxStatus.Name
		return bound != "", nil
	})
	if err != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("claim %s from warm pool %s: %w", claim.Name, claim.Spec.WarmPoolRef.Name, ErrUnclaimed)
	}
	if err != nil {
		return nil, err
	}
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"labels": map[string]string{
		workspace.Label:      "true",
		workspace.OwnerLabel: claim.Labels[workspace.OwnerLabel],
	}}})
	if err != nil {
		return nil, err
	}
	sb, err := f.sandboxes.Patch(ctx, bound, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, fmt.Errorf("label claimed sandbox %s: %w", bound, err)
	}
	return sb, nil
}
