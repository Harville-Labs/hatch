package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	apiwatch "k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/watch"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"
	sandboxclient "sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/typed/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrAlreadyPinned = errors.New("another login pinned a host key first; log in again")

var resumePatch = []byte(`{"spec":{"operatingMode":"` + agentsv1beta1.SandboxOperatingModeRunning + `"}}`)

type Client struct {
	clientset versioned.Interface
	sandboxes sandboxclient.SandboxInterface
	users     dynamic.ResourceInterface
}

func New(clientset versioned.Interface, users dynamic.Interface, namespace string) *Client {
	return &Client{
		clientset: clientset,
		sandboxes: clientset.AgentsV1beta1().Sandboxes(namespace),
		users:     users.Resource(hatchv1alpha1.UserResource).Namespace(namespace),
	}
}

func (c *Client) Observe(ctx context.Context, name workspace.Name) (workspace.Observation, error) {
	sb, err := c.sandboxes.Get(ctx, string(name), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return workspace.Observation{}, nil
	}
	if err != nil {
		return workspace.Observation{}, fmt.Errorf("get sandbox %s: %w", name, err)
	}
	return c.observe(ctx, sb)
}

func (c *Client) Resume(ctx context.Context, name workspace.Name) error {
	if _, err := c.sandboxes.Patch(ctx, string(name), types.MergePatchType, resumePatch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("resume sandbox %s: %w", name, err)
	}
	return nil
}

// PinHostKey records line as the workspace's host key. It refuses to replace a
// pin, including one another login recorded since the caller looked.
func (c *Client) PinHostKey(ctx context.Context, name workspace.Name, line string) error {
	sb, err := c.sandboxes.Get(ctx, string(name), metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("get sandbox %s: %w", name, err)
	}
	if _, pinned := sb.Annotations[workspace.HostKeyAnnotation]; pinned {
		return fmt.Errorf("sandbox %s: %w", name, ErrAlreadyPinned)
	}
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{
		"resourceVersion": sb.ResourceVersion,
		"annotations":     map[string]string{workspace.HostKeyAnnotation: line},
	}})
	if err != nil {
		return err
	}
	if _, err := c.sandboxes.Patch(ctx, string(name), types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("pin host key on sandbox %s: %w", name, err)
	}
	return nil
}

func (c *Client) Await(ctx context.Context, name workspace.Name, done func(workspace.Observation) bool) (workspace.Observation, error) {
	selector := fields.OneTermEqualSelector("metadata.name", string(name)).String()
	lw := cache.ToListWatcherWithWatchListSemantics(&cache.ListWatch{
		ListWithContextFunc: func(ctx context.Context, opts metav1.ListOptions) (runtime.Object, error) {
			opts.FieldSelector = selector
			return c.sandboxes.List(ctx, opts)
		},
		WatchFuncWithContext: func(ctx context.Context, opts metav1.ListOptions) (apiwatch.Interface, error) {
			opts.FieldSelector = selector
			return c.sandboxes.Watch(ctx, opts)
		},
	}, c.clientset)
	var last workspace.Observation
	check := func(event apiwatch.Event) (bool, error) {
		sb, ok := event.Object.(*agentsv1beta1.Sandbox)
		if !ok || sb.Name != string(name) {
			return false, nil
		}
		if event.Type == apiwatch.Deleted {
			last = workspace.Observation{}
			return done(last), nil
		}
		o, err := c.observe(ctx, sb)
		if err != nil {
			return false, err
		}
		last = o
		return done(last), nil
	}
	absent := func(store cache.Store) (bool, error) {
		if len(store.List()) > 0 {
			return false, nil
		}
		last = workspace.Observation{}
		return done(last), nil
	}
	if _, err := watch.UntilWithSync(ctx, lw, &agentsv1beta1.Sandbox{}, absent, check); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return last, fmt.Errorf("wait for sandbox %s: %w", name, err)
	}
	return last, nil
}

func (c *Client) observe(ctx context.Context, sb *agentsv1beta1.Sandbox) (workspace.Observation, error) {
	owner, err := c.owner(ctx, sb.Labels[workspace.OwnerLabel])
	if err != nil {
		return workspace.Observation{}, err
	}
	ready := meta.FindStatusCondition(sb.Status.Conditions, string(agentsv1beta1.SandboxConditionReady))
	o := workspace.Observation{
		Exists:  true,
		Labeled: sb.Labels[workspace.Label] == "true",
		Owner:   owner,
		Mode:    workspace.Running,
		Ready:   ready != nil && ready.Status == metav1.ConditionTrue,
		Expired: ready != nil && ready.Status == metav1.ConditionFalse && ready.Reason == agentsv1beta1.SandboxReasonExpired,
	}
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
		o.Mode = workspace.Suspended
	}
	if line, ok := sb.Annotations[workspace.HostKeyAnnotation]; ok {
		o.HostKey = workspace.HostKeyPin{Pinned: true, Line: line}
	}
	for _, ip := range sb.Status.PodIPs {
		if addr, err := netip.ParseAddr(ip); err == nil {
			o.PodIP = addr
			break
		}
	}
	return o, nil
}

func (c *Client) owner(ctx context.Context, label string) (workspace.Owner, error) {
	name, err := workspace.ParseName(label)
	if err != nil {
		return workspace.Owner{}, nil
	}
	obj, err := c.users.Get(ctx, string(name), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return workspace.Owner{Name: name}, nil
	}
	if err != nil {
		return workspace.Owner{}, fmt.Errorf("get user %s: %w", name, err)
	}
	var user hatchv1alpha1.User
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.UnstructuredContent(), &user); err != nil {
		return workspace.Owner{}, fmt.Errorf("decode user %s: %w", name, err)
	}
	return workspace.Owner{Name: name, Exists: true, Keys: workspace.ParseKeys(user.Spec.SSHKeys)}, nil
}
