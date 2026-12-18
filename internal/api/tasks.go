package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/crew/harness"
	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/crew/taskhttp"
	"github.com/Harville-Labs/hatch/crew/tools"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	DefaultTaskStartWait = 4 * time.Minute
	taskPoll             = 3 * time.Second
	maxListed            = 100
)

var (
	ErrTaskWorkspace = errors.New("workspace is required: name the hatch workspace the agent runs in, and set createIfMissing to create it")
	ErrNoTaskServer  = errors.New("it has no task server: it started before hatch ran tasks, or its image is older than hatch's. sleep_workspace it, then start_task wakes it with one; if it still has none, update_workspace it to hatch's workspace image")
	ErrTaskAsleep    = errors.New("it is asleep, so its tasks can't be read until it wakes. wake_workspace starts it")
	ErrTaskID        = errors.New("a task id is <workspace>.<task>, as start_task answered it")
	ErrTaskNotReady  = errors.New("it didn't start its task server in time; try again in a minute")
	ErrTaskPeer      = errors.New("hatch couldn't reach its task server; try again, and restart the workspace if this keeps happening")
)

// TaskClient reaches the task server of a workspace at addr.
type TaskClient func(addr netip.AddrPort, token string) tools.Backend

// HTTPTasks reaches each workspace's task server over HTTP, bounded by
// timeout, which must outlast get_task's longest wait. Like every peer, it
// follows no redirects and uses no proxy.
func HTTPTasks(timeout time.Duration) TaskClient {
	client := &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(addr netip.AddrPort, token string) tools.Backend {
		return &taskhttp.Client{HTTP: client, Base: "http://" + addr.String(), Header: http.Header{"Authorization": {"Bearer " + token}}}
	}
}

// Tasks runs agent tasks in the caller's workspaces, through each
// workspace's task server. A task's id is <workspace>.<id in the workspace>.
func (s *Service) Tasks(caller workspace.Name) tools.Backend {
	return taskBackend{s: s, caller: caller}
}

type taskBackend struct {
	s      *Service
	caller workspace.Name
}

func (b taskBackend) Start(ctx context.Context, in task.StartInput) (task.View, error) {
	name, err := workspace.ParseName(in.Workspace)
	if in.Workspace == "" || err != nil {
		return task.View{}, errors.Join(ErrTaskWorkspace, err)
	}
	local := in
	local.Workspace, local.CreateIfMissing = "", false
	if _, err := task.ParseStart(local, harness.Names()); err != nil {
		return task.View{}, err
	}
	if in.CreateIfMissing {
		if err := b.create(ctx, name, in.Harness); err != nil {
			return task.View{}, err
		}
	}
	client, err := b.ready(ctx, name)
	if err != nil {
		return task.View{}, err
	}
	v, err := client.Start(ctx, local)
	return labeled(name, v, err)
}

// create makes the workspace when it is missing, with the harness's Remote
// Control, which installs its CLI and keeps it signed in.
func (b taskBackend) create(ctx context.Context, name workspace.Name, h string) error {
	existing, err := b.s.Fleet.Get(ctx, name)
	if err != nil || existing != nil {
		return err
	}
	_, err = b.s.Create(ctx, b.caller, control.CreateInput{Name: string(name), RemoteControl: []string{h}})
	return err
}

// ready wakes the workspace, giving it a task server first if it has none,
// and waits until the server answers.
func (b taskBackend) ready(ctx context.Context, name workspace.Name) (tools.Backend, error) {
	sb, err := b.s.owned(ctx, b.caller, string(name))
	if err != nil {
		return nil, err
	}
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
		if sb, err = b.wake(ctx, name); err != nil {
			return nil, err
		}
	}
	token := control.SignInToken(sb)
	if token == "" {
		return nil, fmt.Errorf("workspace %s: %w", name, ErrNoTaskServer)
	}
	wait := b.s.TaskStartWait
	if wait == 0 {
		wait = DefaultTaskStartWait
	}
	deadline := b.s.Now().Add(wait)
	for {
		ip, err := b.s.Fleet.PodIP(ctx, sb)
		if err != nil && !errors.Is(err, sandbox.ErrNoPod) {
			return nil, err
		}
		if ip.IsValid() {
			client := b.s.TaskClient(netip.AddrPortFrom(ip, login.Port), token)
			_, err := client.List(ctx, task.ListInput{})
			var peer *taskhttp.Error
			switch {
			case err == nil:
				return client, nil
			case errors.As(err, &peer) && (peer.Status == http.StatusNotFound || peer.Status == http.StatusUnauthorized):
				return nil, fmt.Errorf("workspace %s: %w", name, ErrNoTaskServer)
			}
		}
		if b.s.Now().After(deadline) {
			return nil, fmt.Errorf("workspace %s: %w", name, ErrTaskNotReady)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(taskPoll):
		}
	}
}

// wake gives a sleeping workspace a task server if it has none and starts it,
// reading it again under the caller's lock so concurrent wakes agree.
func (b taskBackend) wake(ctx context.Context, name workspace.Name) (*agentsv1beta1.Sandbox, error) {
	defer b.s.lock(b.caller)()
	sb, err := b.s.owned(ctx, b.caller, string(name))
	if err != nil || sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended {
		return sb, err
	}
	if control.SignInToken(sb) == "" {
		if control.Requested(sb) {
			return nil, fmt.Errorf("workspace %s: %w", name, control.ErrRequested)
		}
		next := b.s.Config.Apply(sb, control.Update{Name: name, SignInToken: rand.Text()}, b.s.Now())
		saved, err := b.s.Fleet.Update(ctx, next)
		if err != nil {
			return nil, err
		}
		sb = saved
	}
	return b.s.Fleet.SetMode(ctx, name, agentsv1beta1.SandboxOperatingModeRunning)
}

// reach finds a workspace's running task server without waking it.
func (b taskBackend) reach(ctx context.Context, name workspace.Name) (tools.Backend, error) {
	sb, err := b.s.owned(ctx, b.caller, string(name))
	if err != nil {
		return nil, err
	}
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
		return nil, fmt.Errorf("workspace %s: %w", name, ErrTaskAsleep)
	}
	token := control.SignInToken(sb)
	if token == "" {
		return nil, fmt.Errorf("workspace %s: %w", name, ErrNoTaskServer)
	}
	ip, err := b.s.Fleet.PodIP(ctx, sb)
	if errors.Is(err, sandbox.ErrNoPod) || (err == nil && !ip.IsValid()) {
		return nil, fmt.Errorf("workspace %s: %w", name, ErrSignInStarting)
	}
	if err != nil {
		return nil, err
	}
	return b.s.TaskClient(netip.AddrPortFrom(ip, login.Port), token), nil
}

func splitTaskID(id string) (workspace.Name, string, error) {
	ws, local, ok := strings.Cut(id, ".")
	name, err := workspace.ParseName(ws)
	if !ok || err != nil {
		return "", "", ErrTaskID
	}
	if _, err := task.ParseID(local); err != nil {
		return "", "", err
	}
	return name, local, nil
}

func labeled(name workspace.Name, v task.View, err error) (task.View, error) {
	if err != nil {
		return task.View{}, peerError(name, err)
	}
	v.ID, v.Workspace = string(name)+"."+v.ID, string(name)
	return v, nil
}

func (b taskBackend) Get(ctx context.Context, in task.GetInput) (task.View, error) {
	name, local, err := splitTaskID(in.ID)
	if err != nil {
		return task.View{}, err
	}
	client, err := b.reach(ctx, name)
	if err != nil {
		return task.View{}, err
	}
	v, err := client.Get(ctx, task.GetInput{ID: local, Wait: in.Wait})
	return labeled(name, v, err)
}

func (b taskBackend) Send(ctx context.Context, in task.SendInput) (task.View, error) {
	name, local, err := splitTaskID(in.ID)
	if err != nil {
		return task.View{}, err
	}
	client, err := b.ready(ctx, name)
	if err != nil {
		return task.View{}, err
	}
	v, err := client.Send(ctx, task.SendInput{ID: local, Prompt: in.Prompt})
	return labeled(name, v, err)
}

func (b taskBackend) Cancel(ctx context.Context, in task.IDInput) (task.View, error) {
	name, local, err := splitTaskID(in.ID)
	if err != nil {
		return task.View{}, err
	}
	client, err := b.reach(ctx, name)
	if err != nil {
		return task.View{}, err
	}
	v, err := client.Cancel(ctx, task.IDInput{ID: local})
	return labeled(name, v, err)
}

// List lists the tasks of one workspace, or of every running workspace of
// the caller's; one that is asleep or doesn't answer is skipped.
func (b taskBackend) List(ctx context.Context, in task.ListInput) (task.List, error) {
	var names []workspace.Name
	if in.Workspace != "" {
		name, err := workspace.ParseName(in.Workspace)
		if err != nil {
			return task.List{}, err
		}
		names = []workspace.Name{name}
	} else {
		owned, err := b.s.Fleet.Owned(ctx, b.caller)
		if err != nil {
			return task.List{}, err
		}
		for _, sb := range owned {
			if sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended {
				names = append(names, workspace.Name(sb.Name))
			}
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := task.List{Tasks: []task.Summary{}}
	var only error
	for _, name := range names {
		wg.Go(func() {
			client, err := b.reach(ctx, name)
			var l task.List
			if err == nil {
				l, err = client.List(ctx, task.ListInput{})
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				only = peerError(name, err)
				return
			}
			for _, t := range l.Tasks {
				t.ID, t.Workspace = string(name)+"."+t.ID, string(name)
				out.Tasks = append(out.Tasks, t)
			}
		})
	}
	wg.Wait()
	if in.Workspace != "" && only != nil {
		return task.List{}, only
	}
	slices.SortFunc(out.Tasks, func(a, c task.Summary) int { return c.Created.Compare(a.Created) })
	if len(out.Tasks) > maxListed {
		out.Tasks = out.Tasks[:maxListed]
	}
	return out, nil
}

func (s *webServer) taskRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/workspaces/{name}/tasks", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.Tasks(user).List(r.Context(), task.ListInput{Workspace: r.PathValue("name")})
		s.respond(w, http.StatusOK, list, err)
	}))
}

// taskStatus is the status of a task error the web API answers.
func taskStatus(err error) int {
	var peer *taskhttp.Error
	switch {
	case errors.Is(err, task.ErrNotFound), errors.Is(err, ErrTaskID):
		return http.StatusNotFound
	case errors.Is(err, ErrNoTaskServer), errors.Is(err, ErrTaskAsleep), errors.Is(err, ErrTaskNotReady), errors.Is(err, task.ErrBusy), errors.Is(err, task.ErrNoSession):
		return http.StatusConflict
	case errors.As(err, &peer) && peer.Status >= http.StatusInternalServerError, errors.Is(err, ErrTaskPeer):
		return http.StatusBadGateway
	}
	return 0
}

// peerError names the workspace in err, and hides how its task server
// failed to answer, which names the pod's address, behind ErrTaskPeer.
func peerError(name workspace.Name, err error) error {
	var peer *taskhttp.Error
	var transport *url.Error
	if errors.As(err, &transport) && !errors.As(err, &peer) {
		err = ErrTaskPeer
	}
	return fmt.Errorf("workspace %s: %w", name, err)
}
