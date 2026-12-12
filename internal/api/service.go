// Package api is the hatch API: the operations the MCP tools expose, always on
// behalf of one caller and only on that caller's own workspaces.
package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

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
}

type Service struct {
	Config         control.Config
	Fleet          Fleet
	Builds         Builds
	Screens        Screens
	Now            func() time.Time
	RestartTimeout time.Duration
	Metrics        *Metrics

	mu    sync.Mutex
	locks map[workspace.Name]*sync.Mutex
}

// lock serializes the changes one caller makes, so two concurrent creates
// can't both pass the quota check. The API runs as a single replica.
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
	c, err := s.Config.ParseCreate(caller, in)
	if err != nil {
		return control.Workspace{}, err
	}
	defer s.lock(caller)()
	if existing, err := s.Fleet.Get(ctx, c.Name); err != nil || existing != nil {
		return control.Workspace{}, errors.Join(err, existsError(existing))
	}
	sb := s.Config.Render(caller, c, s.Now())
	if err := s.admit(ctx, caller, "", &sb.Spec.SandboxBlueprint); err != nil {
		return control.Workspace{}, err
	}
	created, err := s.Fleet.Create(ctx, sb)
	if err != nil {
		return control.Workspace{}, err
	}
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
	if err := s.admit(ctx, caller, "", &blueprint); err != nil {
		return control.Workspace{}, err
	}
	sb, err := s.Fleet.Claim(ctx, control.Claim(caller, r, s.Now()))
	if err != nil {
		return control.Workspace{}, err
	}
	return s.Config.Detail(sb), nil
}

// Update saves the change and, when it touches the pod of a running
// workspace, restarts the pod by suspending and resuming it. The home volume
// stays.
func (s *Service) Update(ctx context.Context, caller workspace.Name, in control.UpdateInput) (control.Workspace, error) {
	u, err := s.Config.ParseUpdate(caller, in)
	if err != nil {
		return control.Workspace{}, err
	}
	defer s.lock(caller)()
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.Workspace{}, err
	}
	if control.Requested(sb) {
		return control.Workspace{}, fmt.Errorf("workspace %s: %w", u.Name, control.ErrRequested)
	}
	next := control.Apply(sb, u, s.Now())
	if err := s.admit(ctx, caller, u.Name, &next.Spec.SandboxBlueprint); err != nil {
		return control.Workspace{}, err
	}
	restart := (u.Image != "" || u.Size != nil) && sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended
	if restart {
		next.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	}
	saved, err := s.Fleet.Update(ctx, next)
	if err != nil || !restart {
		return s.detail(saved, err)
	}
	wait, cancel := context.WithTimeout(ctx, s.RestartTimeout)
	defer cancel()
	if err := s.Fleet.AwaitSandbox(wait, u.Name, control.Stopped); err != nil {
		if wait.Err() != nil && ctx.Err() == nil {
			return control.Workspace{}, fmt.Errorf("workspace %s: %w", u.Name, ErrRestartTimeout)
		}
		return control.Workspace{}, err
	}
	return s.detail(s.Fleet.SetMode(ctx, u.Name, agentsv1beta1.SandboxOperatingModeRunning))
}

func (s *Service) Sleep(ctx context.Context, caller workspace.Name, in control.NameInput) (control.Workspace, error) {
	return s.setMode(ctx, caller, in, agentsv1beta1.SandboxOperatingModeSuspended)
}

func (s *Service) Wake(ctx context.Context, caller workspace.Name, in control.NameInput) (control.Workspace, error) {
	return s.setMode(ctx, caller, in, agentsv1beta1.SandboxOperatingModeRunning)
}

func (s *Service) setMode(ctx context.Context, caller workspace.Name, in control.NameInput, mode agentsv1beta1.SandboxOperatingMode) (control.Workspace, error) {
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.Workspace{}, err
	}
	return s.detail(s.Fleet.SetMode(ctx, workspace.Name(sb.Name), mode))
}

func (s *Service) Delete(ctx context.Context, caller workspace.Name, in control.DeleteInput) error {
	name, err := control.ParseDelete(in)
	if err != nil {
		return err
	}
	defer s.lock(caller)()
	sb, err := s.owned(ctx, caller, string(name))
	if err != nil {
		return err
	}
	return s.Fleet.Delete(ctx, sb)
}

// owned returns the caller's workspace, and the same not-found error for a
// missing Sandbox and for one someone else owns.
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
		used = append(used, control.ResourcesOf(owned[i].Spec.SandboxBlueprint))
	}
	return control.Report(user.Spec.Quota, control.UsageOf(used)), nil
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

// admit checks the caller's quota for replacing the workspace named replaces
// (none when empty) with one built from next.
func (s *Service) admit(ctx context.Context, caller, replaces workspace.Name, next *agentsv1beta1.SandboxBlueprint) error {
	user, owned, err := s.holdings(ctx, caller)
	if err != nil {
		return err
	}
	var before, after []control.Resources
	for i := range owned {
		r := control.ResourcesOf(owned[i].Spec.SandboxBlueprint)
		before = append(before, r)
		if workspace.Name(owned[i].Name) != replaces {
			after = append(after, r)
		}
	}
	after = append(after, control.ResourcesOf(*next))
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
