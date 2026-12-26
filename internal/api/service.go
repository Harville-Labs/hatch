// Package api is the hatch API: the operations the MCP tools expose, always on
// behalf of one caller and only on that caller's own workspaces.
package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	extensionsv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const DefaultRestartTimeout = 2 * time.Minute

var ErrRestartTimeout = errors.New("the workspace's pod didn't stop in time to restart with the change; it is suspended with the change saved, so wake_workspace starts it")

type Fleet interface {
	User(ctx context.Context, name workspace.Name) (*hatchv1alpha1.User, error)
	Users(ctx context.Context) ([]*hatchv1alpha1.User, error)
	Workspaces(ctx context.Context) ([]agentsv1beta1.Sandbox, error)
	IdentityOwner(ctx context.Context, id workspace.Identity) (workspace.Name, error)
	Owned(ctx context.Context, owner workspace.Name) ([]agentsv1beta1.Sandbox, error)
	Get(ctx context.Context, name workspace.Name) (*agentsv1beta1.Sandbox, error)
	Create(ctx context.Context, sb *agentsv1beta1.Sandbox) (*agentsv1beta1.Sandbox, error)
	Update(ctx context.Context, sb *agentsv1beta1.Sandbox) (*agentsv1beta1.Sandbox, error)
	SetMode(ctx context.Context, name workspace.Name, mode agentsv1beta1.SandboxOperatingMode) (*agentsv1beta1.Sandbox, error)
	AwaitSandbox(ctx context.Context, name workspace.Name, done func(*agentsv1beta1.Sandbox) bool) error
	Delete(ctx context.Context, sb *agentsv1beta1.Sandbox) error
	Pool(ctx context.Context, name workspace.Name) (agentsv1beta1.SandboxBlueprint, error)
	Claim(ctx context.Context, claim *extensionsv1beta1.SandboxClaim) (*agentsv1beta1.Sandbox, error)
	PodIP(ctx context.Context, sb *agentsv1beta1.Sandbox) (netip.Addr, error)
	RunningPod(ctx context.Context, sb *agentsv1beta1.Sandbox) (*corev1.Pod, control.Arch, error)
	Resize(ctx context.Context, pod *corev1.Pod, container string, r corev1.ResourceRequirements) error
	CreateSecret(ctx context.Context, secret *corev1.Secret) error
	SetSSHKeys(ctx context.Context, name workspace.Name, resourceVersion string, keys workspace.Keys) (*hatchv1alpha1.User, error)
	SetTokensAndKeys(ctx context.Context, name workspace.Name, resourceVersion string, tokens []workspace.APIToken, keys workspace.Keys) (*hatchv1alpha1.User, error)
	SetAPITokens(ctx context.Context, name workspace.Name, resourceVersion string, tokens []workspace.APIToken) (*hatchv1alpha1.User, error)
	TokenOwner(ctx context.Context, hash string, now time.Time) (workspace.Name, workspace.APIToken, error)
	SetTemplates(ctx context.Context, name workspace.Name, resourceVersion string, templates []hatchv1alpha1.WorkspaceTemplate) (*hatchv1alpha1.User, error)
	EnvNames(ctx context.Context, owner workspace.Name) ([]string, error)
	SetEnv(ctx context.Context, owner workspace.Name, name, value string) ([]string, error)
	UnsetEnv(ctx context.Context, owner workspace.Name, name string) ([]string, error)
	EnvAnnotation(ctx context.Context, owner workspace.Name, key string) (string, error)
	PatchEnv(ctx context.Context, owner workspace.Name, annotations map[string]string, data map[string][]byte) ([]string, error)
	Checkpoints(ctx context.Context, owner workspace.Name) ([]unstructured.Unstructured, error)
	CreateCheckpoint(ctx context.Context, snapshot *unstructured.Unstructured) (*unstructured.Unstructured, error)
	DeleteCheckpoint(ctx context.Context, name string) error
	EnsureVolumeClaim(ctx context.Context, claim *corev1.PersistentVolumeClaim) error
	Logs(ctx context.Context, sb *agentsv1beta1.Sandbox, opts *corev1.PodLogOptions) ([]byte, error)
	Nodes(ctx context.Context) ([]corev1.Node, error)
}

type Service struct {
	Config      control.Config
	Fleet       Fleet
	Builds      Builds
	Screens     Screens
	LoginPods   LoginPods
	LoginAgent  LoginAgent
	SignInAgent SignInAgent
	TaskClient  TaskClient
	// CommandClient reaches a workspace's command server.
	CommandClient CommandClient
	// TaskStartWait bounds how long start_task waits for a workspace's task
	// server to answer; zero means DefaultTaskStartWait.
	TaskStartWait  time.Duration
	Now            func() time.Time
	RestartTimeout time.Duration
	Metrics        *Metrics
	// AppURL is the web app's origin, such as https://hatch.example.com,
	// where tools send the owner for steps only a person can do; empty when
	// this hatch serves no web app.
	AppURL string
	// GatewayHostKey is the gateway's SSH host key, which every workspace's
	// MCP key Secret pins.
	GatewayHostKey ssh.PublicKey

	mu    sync.Mutex
	locks map[workspace.Name]*sync.Mutex
	waits *slots

	placing map[workspace.Name]int
}

func (s *Service) lock(caller workspace.Name) func() {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = map[workspace.Name]*sync.Mutex{}
	}
	l, ok := s.locks[caller]
	if !ok {
		l = &sync.Mutex{}
		s.locks[caller] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (s *Service) List(ctx context.Context, caller workspace.Name) ([]control.Workspace, error) {
	owned, err := s.Fleet.Owned(ctx, caller)
	if err != nil {
		return nil, err
	}
	views := make([]control.Workspace, 0, len(owned))
	for i := range owned {
		views = append(views, s.Config.View(&owned[i]))
	}
	slices.SortFunc(views, func(a, b control.Workspace) int { return strings.Compare(a.Name, b.Name) })
	return views, nil
}

func (s *Service) Get(ctx context.Context, caller workspace.Name, in control.NameInput) (control.Workspace, error) {
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.Workspace{}, err
	}
	return s.Config.Detail(sb), nil
}

func (s *Service) Create(ctx context.Context, caller workspace.Name, in control.CreateInput) (control.Workspace, error) {
	in, err := s.fromTemplate(ctx, caller, in)
	if err != nil {
		return control.Workspace{}, err
	}
	return s.create(ctx, caller, in, nil)
}

func (s *Service) create(ctx context.Context, caller workspace.Name, in control.CreateInput, first *firstTask) (control.Workspace, error) {
	asked := time.Now()
	if in.Name == "" {
		in.Name = newName()
	}
	c, err := s.Config.ParseCreate(caller, in)
	if err != nil {
		return control.Workspace{}, err
	}
	if c.Arch != "" {
		available, err := s.architectures(ctx)
		if err != nil {
			return control.Workspace{}, err
		}
		if err := control.Placeable(c.Arch, available); err != nil {
			return control.Workspace{}, err
		}
	}
	c.SignInToken = rand.Text()
	defer s.lock(caller)()
	if existing, err := s.Fleet.Get(ctx, c.Name); err != nil || existing != nil {
		return control.Workspace{}, errors.Join(err, existsError(existing))
	}
	key, err := control.NewMCPKey(rand.Reader)
	if err != nil {
		return control.Workspace{}, err
	}
	sb := control.WithMCPKey(s.Config.Render(caller, c, s.Now()), key.Public)
	var files map[string][]byte
	if first != nil {
		sb = control.WithSpawned(sb, first.spawned)
		if first.group != "" {
			sb = control.WithGroup(sb, first.group)
		}
		if files, err = first.order.Files(first.bundle); err != nil {
			return control.Workspace{}, err
		}
	}
	if err := s.startFrom(ctx, caller, in, sb); err != nil {
		return control.Workspace{}, err
	}
	if err := s.Config.Runnable(sb); err != nil {
		return control.Workspace{}, err
	}
	if err := s.admit(ctx, caller, "", s.Config.Held(sb)); err != nil {
		return control.Workspace{}, err
	}
	if err := s.ensureLogins(ctx, caller); err != nil {
		return control.Workspace{}, err
	}
	created, err := s.Fleet.Create(ctx, sb)
	if err != nil {
		return control.Workspace{}, err
	}
	secret := s.Config.MCPKeySecret(created, key, s.GatewayHostKey)
	maps.Copy(secret.Data, files)
	if err := s.Fleet.CreateSecret(ctx, secret); err != nil {
		return control.Workspace{}, errors.Join(fmt.Errorf("workspace %s: its pod can't start without its MCP key, so it was deleted: %w", c.Name, err), s.Fleet.Delete(ctx, created))
	}
	go s.timeStart(ctx, "new", created, asked)
	return s.Config.Detail(created), nil
}

func (s *Service) Request(ctx context.Context, caller workspace.Name, in control.RequestInput) (control.Workspace, error) {
	r, err := s.Config.ParseRequest(in)
	if err != nil {
		return control.Workspace{}, err
	}
	defer s.lock(caller)()
	blueprint, err := s.Fleet.Pool(ctx, r.Pool)
	if err != nil {
		return control.Workspace{}, err
	}
	if err := s.admit(ctx, caller, "", s.Config.ResourcesOf(blueprint)); err != nil {
		return control.Workspace{}, err
	}
	asked := time.Now()
	sb, err := s.Fleet.Claim(ctx, control.Claim(caller, r, s.Now()))
	if err != nil {
		s.Metrics.started("pool", asked, err)
		return control.Workspace{}, err
	}
	go s.timeStart(ctx, "pool", sb, asked)
	return s.Config.Detail(sb), nil
}

// Update saves the change and, when it touches the pod of a running
// workspace, resizes the pod in place if the change is a size the runtime can
// apply live, and otherwise restarts the pod by suspending and resuming it.
// The home volume stays.
func (s *Service) Update(ctx context.Context, caller workspace.Name, in control.UpdateInput) (control.Workspace, error) {
	u, err := s.Config.ParseUpdate(caller, in)
	if err != nil {
		return control.Workspace{}, err
	}
	if u.Image != "" || u.Size != nil || u.SetRemoteControl {
		u.SignInToken = rand.Text()
	}
	defer s.lock(caller)()
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.Workspace{}, err
	}
	if control.Requested(sb) {
		return control.Workspace{}, fmt.Errorf("workspace %s: %w", u.Name, control.ErrRequested)
	}
	next := s.Config.Apply(sb, u, s.Now())
	if err := s.Config.Runnable(next); err != nil {
		return control.Workspace{}, err
	}
	if err := s.admit(ctx, caller, u.Name, s.Config.Held(next)); err != nil {
		return control.Workspace{}, err
	}
	if err := s.ensureLogins(ctx, caller); err != nil {
		return control.Workspace{}, err
	}
	remoteControlChanged := !slices.Equal(control.RemoteControlOf(sb), control.RemoteControlOf(next)) ||
		control.SignInToken(sb) != control.SignInToken(next)
	rewired := control.EgressRewired(sb, next)
	running := sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended
	switch {
	case !running || (u.Image == "" && u.Size == nil && !remoteControlChanged && !rewired):
		return s.detail(s.Fleet.Update(ctx, next))
	case u.Image == "" && !remoteControlChanged && !rewired:
		return s.resize(context.WithoutCancel(ctx), sb, next)
	default:
		return s.restartWith(context.WithoutCancel(ctx), next, nil)
	}
}

func (s *Service) resize(ctx context.Context, prev, next *agentsv1beta1.Sandbox) (control.Workspace, error) {
	pod, arch, err := s.Fleet.RunningPod(ctx, prev)
	if err != nil {
		return s.restartWith(ctx, next, fmt.Errorf("no running pod to resize: %w", err))
	}
	resources, err := s.Config.LiveResize(prev, next, arch)
	if err != nil {
		return s.restartWith(ctx, next, err)
	}
	saved, err := s.Fleet.Update(ctx, next)
	if err != nil {
		return control.Workspace{}, err
	}
	wait, cancel := context.WithTimeout(ctx, s.RestartTimeout)
	defer cancel()
	if why := s.Fleet.Resize(wait, pod, control.Container, resources); why != nil {
		suspended, err := s.Fleet.SetMode(ctx, workspace.Name(saved.Name), agentsv1beta1.SandboxOperatingModeSuspended)
		if err != nil {
			return control.Workspace{}, err
		}
		restarted, err := s.restart(ctx, suspended)
		return s.restarted(restarted, err, why)
	}
	w := s.Config.Detail(saved)
	w.Change = control.Resized
	return w, nil
}

func (s *Service) restartWith(ctx context.Context, next *agentsv1beta1.Sandbox, why error) (control.Workspace, error) {
	next.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	saved, err := s.Fleet.Update(ctx, next)
	if err != nil {
		return control.Workspace{}, err
	}
	restarted, err := s.restart(ctx, saved)
	return s.restarted(restarted, err, why)
}

func (s *Service) restarted(sb *agentsv1beta1.Sandbox, err, why error) (control.Workspace, error) {
	w, err := s.detail(sb, err)
	if err != nil {
		return w, err
	}
	w.Change = control.Restarted
	if why != nil {
		w.RestartReason = why.Error()
	}
	return w, nil
}

func (s *Service) restart(ctx context.Context, suspended *agentsv1beta1.Sandbox) (*agentsv1beta1.Sandbox, error) {
	name := workspace.Name(suspended.Name)
	wait, cancel := context.WithTimeout(ctx, s.RestartTimeout)
	defer cancel()
	if err := s.Fleet.AwaitSandbox(wait, name, control.StoppedSince(suspended.Generation)); err != nil {
		if wait.Err() != nil {
			return nil, fmt.Errorf("workspace %s: %w", name, ErrRestartTimeout)
		}
		return nil, err
	}
	return s.Fleet.SetMode(ctx, name, agentsv1beta1.SandboxOperatingModeRunning)
}

func (s *Service) Sleep(ctx context.Context, caller workspace.Name, in control.NameInput) (control.Workspace, error) {
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.Workspace{}, err
	}
	return s.detail(s.Fleet.SetMode(ctx, workspace.Name(sb.Name), agentsv1beta1.SandboxOperatingModeSuspended))
}

func (s *Service) Wake(ctx context.Context, caller workspace.Name, in control.NameInput) (control.Workspace, error) {
	defer s.lock(caller)()
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.Workspace{}, err
	}
	return s.detail(s.resume(ctx, caller, workspace.Name(sb.Name)))
}

func (s *Service) resume(ctx context.Context, caller, name workspace.Name) (*agentsv1beta1.Sandbox, error) {
	user, owned, err := s.holdings(ctx, caller)
	if err != nil {
		return nil, err
	}
	if err := s.Config.AdmitWake(user.Spec.Quota, owned, string(name)); err != nil {
		return nil, err
	}
	return s.Fleet.SetMode(ctx, name, agentsv1beta1.SandboxOperatingModeRunning)
}

var ErrDeleteSelf = errors.New("a workspace can't delete itself through its MCP key: the session ends with its pod, so the result could never arrive; delete it from where you started it, or put it to sleep with sleep_workspace")

// Delete deletes one of the caller's workspaces, but never the one the call
// comes from.
func (s *Service) Delete(ctx context.Context, caller workspace.Caller, in control.DeleteInput) error {
	name, err := control.ParseDelete(in)
	if err != nil {
		return err
	}
	if name == caller.Workspace {
		return fmt.Errorf("workspace %s: %w", name, ErrDeleteSelf)
	}
	defer s.lock(caller.User)()
	sb, err := s.owned(ctx, caller.User, string(name))
	if err != nil {
		return err
	}
	return s.Fleet.Delete(ctx, sb)
}

func (s *Service) ensureLogins(ctx context.Context, caller workspace.Name) error {
	if !s.Config.Logins.Enabled {
		return nil
	}
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return err
	}
	return s.Fleet.EnsureVolumeClaim(ctx, s.Config.LoginVolumeClaim(user))
}

func (s *Service) owned(ctx context.Context, caller workspace.Name, raw string) (*agentsv1beta1.Sandbox, error) {
	name, err := workspace.ParseName(raw)
	if err != nil {
		return nil, err
	}
	sb, err := s.Fleet.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if !control.Owns(sb, caller) {
		return nil, fmt.Errorf("workspace %s: %w", name, workspace.ErrNotFound)
	}
	return sb, nil
}

// Quota reports the caller's quota and what their workspaces count against
// it, as admit counts them.
func (s *Service) Quota(ctx context.Context, caller workspace.Name, _ struct{}) (control.QuotaReport, error) {
	user, owned, err := s.holdings(ctx, caller)
	if err != nil {
		return control.QuotaReport{}, err
	}
	used := make([]control.Resources, 0, len(owned))
	for i := range owned {
		used = append(used, s.Config.Held(&owned[i]))
	}
	report := control.Report(user.Spec.Quota, control.UsageOf(used))
	report.Sizes = s.Config.FormOptions().Sizes
	report.Architectures, err = s.architectures(ctx)
	return report, err
}

func (s *Service) architectures(ctx context.Context) ([]control.Arch, error) {
	nodes, err := s.Fleet.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	return s.Config.Available(nodes), nil
}

func (s *Service) holdings(ctx context.Context, caller workspace.Name) (*hatchv1alpha1.User, []agentsv1beta1.Sandbox, error) {
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return nil, nil, err
	}
	owned, err := s.Fleet.Owned(ctx, caller)
	if err != nil {
		return nil, nil, err
	}
	return user, owned, nil
}

func (s *Service) admit(ctx context.Context, caller, replaces workspace.Name, next control.Resources) error {
	user, owned, err := s.holdings(ctx, caller)
	if err != nil {
		return err
	}
	var before, after []control.Resources
	for i := range owned {
		r := s.Config.Held(&owned[i])
		before = append(before, r)
		if workspace.Name(owned[i].Name) != replaces {
			after = append(after, r)
		}
	}
	after = append(after, next)
	return control.Admit(user.Spec.Quota, before, after)
}

func (s *Service) detail(sb *agentsv1beta1.Sandbox, err error) (control.Workspace, error) {
	if err != nil {
		return control.Workspace{}, err
	}
	return s.Config.Detail(sb), nil
}

var ErrExists = errors.New("the name is taken; pick another")

func existsError(sb *agentsv1beta1.Sandbox) error {
	if sb == nil {
		return nil
	}
	return fmt.Errorf("workspace %s: %w", sb.Name, ErrExists)
}

func newName() string {
	return "ws-" + strings.ToLower(rand.Text()[:6])
}
