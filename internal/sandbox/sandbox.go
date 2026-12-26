package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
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
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrAlreadyPinned = errors.New("another login pinned a host key first; log in again")

func setMode(ctx context.Context, sandboxes sandboxclient.SandboxInterface, name string, mode agentsv1beta1.SandboxOperatingMode) (*agentsv1beta1.Sandbox, error) {
	change := map[string]any{"spec": map[string]any{"operatingMode": mode}}
	if mode == agentsv1beta1.SandboxOperatingModeSuspended {
		change["metadata"] = map[string]any{"annotations": map[string]any{idle.SetupStatusAnnotation: nil}}
	}
	patch, err := json.Marshal(change)
	if err != nil {
		return nil, err
	}
	sb, err := sandboxes.Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, fmt.Errorf("set sandbox %s to %s: %w", name, mode, err)
	}
	return sb, nil
}

type Client struct {
	// Config is what Resume counts a workspace's quota with; only its GPU
	// resource matters there.
	Config control.Config

	wakes      sync.Mutex
	clientset  versioned.Interface
	sandboxes  sandboxclient.SandboxInterface
	userClient dynamic.ResourceInterface
	tokens     *tokenCache
}

func New(clientset versioned.Interface, users dynamic.Interface, namespace string) *Client {
	return &Client{
		clientset:  clientset,
		sandboxes:  clientset.AgentsV1beta1().Sandboxes(namespace),
		userClient: users.Resource(hatchv1alpha1.UserResource).Namespace(namespace),
		tokens:     &tokenCache{},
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

func (c *Client) Owned(ctx context.Context, owner workspace.Name) ([]agentsv1beta1.Sandbox, error) {
	selector := labels.SelectorFromSet(labels.Set{workspace.Label: "true", workspace.OwnerLabel: string(owner)}).String()
	list, err := c.sandboxes.List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, fmt.Errorf("list workspaces of %s: %w", owner, err)
	}
	return list.Items, nil
}

// Resume wakes a workspace if its owner's quota has room for it.
func (c *Client) Resume(ctx context.Context, name workspace.Name) error {
	c.wakes.Lock()
	defer c.wakes.Unlock()
	sb, err := c.sandboxes.Get(ctx, string(name), metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("get sandbox %s: %w", name, err)
	}
	owner := workspace.Name(sb.Labels[workspace.OwnerLabel])
	user, err := c.User(ctx, owner)
	if err != nil {
		return err
	}
	owned, err := c.Owned(ctx, owner)
	if err != nil {
		return err
	}
	if err := c.Config.AdmitWake(user.Spec.Quota, owned, string(name)); err != nil {
		return err
	}
	if _, err := setMode(ctx, c.sandboxes, string(name), agentsv1beta1.SandboxOperatingModeRunning); err != nil {
		return err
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
	var last workspace.Observation
	err := c.watch(ctx, name, func(sb *agentsv1beta1.Sandbox) (bool, error) {
		last = workspace.Observation{}
		if sb != nil {
			o, err := c.observe(ctx, sb)
			if err != nil {
				return false, err
			}
			last = o
		}
		return done(last), nil
	})
	return last, err
}

func (c *Client) watch(ctx context.Context, name workspace.Name, check func(*agentsv1beta1.Sandbox) (bool, error)) error {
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
	event := func(event apiwatch.Event) (bool, error) {
		sb, ok := event.Object.(*agentsv1beta1.Sandbox)
		if !ok || sb.Name != string(name) {
			return false, nil
		}
		if event.Type == apiwatch.Deleted {
			return check(nil)
		}
		return check(sb)
	}
	absent := func(store cache.Store) (bool, error) {
		if len(store.List()) > 0 {
			return false, nil
		}
		return check(nil)
	}
	if _, err := watch.UntilWithSync(ctx, lw, &agentsv1beta1.Sandbox{}, absent, event); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("wait for sandbox %s: %w", name, err)
	}
	return nil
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
	user, err := c.User(ctx, name)
	if errors.Is(err, ErrNoUser) {
		return workspace.Owner{Name: name}, nil
	}
	if err != nil {
		return workspace.Owner{}, err
	}
	return ownerOf(user), nil
}

var ErrNoUser = errors.New("no User with that name")

func (c *Client) User(ctx context.Context, name workspace.Name) (*hatchv1alpha1.User, error) {
	obj, err := c.userClient.Get(ctx, string(name), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("user %s: %w", name, ErrNoUser)
	}
	if err != nil {
		return nil, fmt.Errorf("get user %s: %w", name, err)
	}
	return decodeUser(obj.UnstructuredContent())
}

// Grants reads what decides who may log in now: every User's active keys,
// every workspace's owner, and the workspaces' MCP keys.
func (c *Client) Grants(ctx context.Context) (workspace.Grants, error) {
	users, err := c.Users(ctx)
	if err != nil {
		return workspace.Grants{}, err
	}
	g := workspace.Grants{Users: make([]workspace.Owner, 0, len(users)), Workspaces: map[workspace.Name]workspace.Name{}}
	for _, u := range users {
		g.Users = append(g.Users, ownerOf(u))
	}
	selector := labels.SelectorFromSet(labels.Set{workspace.Label: "true"}).String()
	list, err := c.sandboxes.List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return workspace.Grants{}, fmt.Errorf("list workspaces: %w", err)
	}
	for _, sb := range list.Items {
		owner := workspace.Name(sb.Labels[workspace.OwnerLabel])
		g.Workspaces[workspace.Name(sb.Name)] = owner
		if line, ok := sb.Annotations[workspace.MCPKeyAnnotation]; ok {
			g.MCPKeys = append(g.MCPKeys, workspace.WorkspaceKey{Workspace: workspace.Name(sb.Name), Owner: owner, Line: line})
		}
	}
	return g, nil
}

// RecordUse records in the User's status that the key with fingerprint
// logged in at now, unless it was recorded less than workspace.UseInterval
// ago, and forgets the times of keys the User no longer has.
func (c *Client) RecordUse(ctx context.Context, name workspace.Name, fingerprint string, now time.Time) error {
	user, err := c.User(ctx, name)
	if err != nil {
		return err
	}
	last := make(map[string]time.Time, len(user.Status.KeysLastUsed))
	for fp, at := range user.Status.KeysLastUsed {
		last[fp] = at.Time
	}
	change := workspace.UsePatch(user.Spec.SSHKeys, last, fingerprint, now)
	if change == nil {
		return nil
	}
	patch, err := json.Marshal(map[string]any{"status": map[string]any{"keysLastUsed": change}})
	if err != nil {
		return err
	}
	if _, err := c.userClient.Patch(ctx, string(name), types.MergePatchType, patch, metav1.PatchOptions{}, "status"); err != nil {
		return fmt.Errorf("record the last use of a key in user %s's status: %w", name, err)
	}
	return nil
}

// IdentityOwner names the one User whose spec.oidc is id.
func (c *Client) IdentityOwner(ctx context.Context, id workspace.Identity) (workspace.Name, error) {
	users, err := c.Users(ctx)
	if err != nil {
		return "", err
	}
	var mappings []workspace.Mapping
	for _, u := range users {
		if o := u.Spec.OIDC; o != nil {
			mappings = append(mappings, workspace.Mapping{Name: workspace.Name(u.Name), Identity: workspace.Identity{Issuer: o.Issuer, Subject: o.Subject}})
		}
	}
	return workspace.IdentityOwner(mappings, id)
}

// Users lists the Users whose names are valid workspace user names.
func (c *Client) Users(ctx context.Context) ([]*hatchv1alpha1.User, error) {
	list, err := c.userClient.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	users := make([]*hatchv1alpha1.User, 0, len(list.Items))
	for _, item := range list.Items {
		user, err := decodeUser(item.UnstructuredContent())
		if err != nil {
			return nil, err
		}
		if _, err := workspace.ParseName(user.Name); err == nil {
			users = append(users, user)
		}
	}
	return users, nil
}

func decodeUser(content map[string]any) (*hatchv1alpha1.User, error) {
	var user hatchv1alpha1.User
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(content, &user); err != nil {
		return nil, fmt.Errorf("decode user: %w", err)
	}
	return &user, nil
}

func ownerOf(user *hatchv1alpha1.User) workspace.Owner {
	return workspace.Owner{Name: workspace.Name(user.Name), Exists: true, Keys: workspace.ParseKeys(KeysOf(user).Active(time.Now()))}
}

// KeysOf reads a User's sshKeys and the computers some of them belong to.
func KeysOf(user *hatchv1alpha1.User) workspace.Keys {
	k := workspace.Keys{Lines: user.Spec.SSHKeys}
	for _, c := range user.Spec.Computers {
		k.Computers = append(k.Computers, workspace.Computer{
			Name: c.Name, Fingerprint: c.Fingerprint, Origin: c.Origin, ConnectedAt: c.ConnectedAt.Time, ExpiresAt: c.ExpiresAt.Time,
		})
	}
	return k
}
