package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/crew/harness"
	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/spawn"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	maxGroupPrefix = 56
	memberTimeout  = 5 * time.Second
)

var (
	ErrGroupOrWorkspace = errors.New("give group, to let hatch pick the machine, or workspace, to name it, not both")
	ErrGroupMachines    = errors.New("machines needs a group and can't be negative")
	ErrGroupFull        = errors.New("none of its machines runs this harness and it can't have another; raise machines, delete one, or add the harness to the template's remoteControl")
)

func (b taskBackend) startInGroup(ctx context.Context, in task.StartInput) (task.View, error) {
	group, err := workspace.ParseName(in.Group)
	if err != nil {
		return task.View{}, err
	}
	template, err := b.s.fromTemplate(ctx, b.caller, control.CreateInput{Template: in.Group})
	if err != nil {
		return task.View{}, err
	}
	local := task.StartInput{Harness: in.Harness, Prompt: in.Prompt, Repo: in.Repo, Branch: in.Branch}
	if local.Repo == "" {
		local.Repo = template.Repo
	}
	if _, err := task.ParseStart(local, harness.Names()); err != nil {
		return task.View{}, err
	}
	full := map[workspace.Name]bool{}
	var refused error
	for {
		name, v, err := b.place(ctx, group, in.Machines, template, local, full)
		if err != nil {
			return task.View{}, errors.Join(err, refused)
		}
		if name == "" {
			return v, nil
		}
		v, err = b.startOn(ctx, name, local)
		if !errors.Is(err, control.ErrQuota) {
			return v, err
		}
		full[name], refused = true, err
	}
}

func (b taskBackend) startOn(ctx context.Context, name workspace.Name, in task.StartInput) (task.View, error) {
	defer b.s.placed(name, -1)
	client, err := b.ready(ctx, name)
	if err != nil {
		return task.View{}, err
	}
	v, err := client.Start(ctx, in)
	return labeled(name, v, err)
}

func (b taskBackend) place(ctx context.Context, group workspace.Name, machines int, template control.CreateInput, in task.StartInput, asleep map[workspace.Name]bool) (workspace.Name, task.View, error) {
	defer b.s.lock(b.caller + "/" + group)()
	members, total, err := b.members(ctx, group, in.Harness)
	if err != nil {
		return "", task.View{}, err
	}
	refused := ErrGroupFull
	for _, m := range control.Place(members, machines == 0 || total < machines) {
		if m != nil && asleep[m.Name] {
			continue
		}
		if m != nil {
			b.s.placed(m.Name, 1)
			return m.Name, task.View{}, nil
		}
		v, err := b.grow(ctx, group, template, in)
		if !errors.Is(err, control.ErrQuota) {
			return "", v, err
		}
		refused = err
	}
	return "", task.View{}, fmt.Errorf("group %s: %w", group, refused)
}

func (b taskBackend) members(ctx context.Context, group workspace.Name, h string) (members []control.Member, total int, err error) {
	owned, err := b.s.Fleet.Owned(ctx, b.caller)
	if err != nil {
		return nil, 0, err
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := range owned {
		sb := &owned[i]
		if control.GroupOf(sb) != string(group) {
			continue
		}
		total++
		if !slices.Contains(control.RemoteControlOf(sb), h) {
			continue
		}
		wg.Go(func() {
			m := control.Member{Name: workspace.Name(sb.Name), Awake: sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended}
			m.Tasks = b.s.placed(m.Name, 0)
			if m.Awake {
				ctx, cancel := context.WithTimeout(ctx, memberTimeout)
				defer cancel()
				l, err := b.List(ctx, task.ListInput{Workspace: sb.Name})
				m.Silent = err != nil
				m.Failed = len(l.Tasks) > 0 && l.Tasks[0].State == task.Failed
				for _, t := range l.Tasks {
					if !t.State.Done() {
						m.Tasks++
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			members = append(members, m)
		})
	}
	wg.Wait()
	return members, total, nil
}

func (b taskBackend) grow(ctx context.Context, group workspace.Name, create control.CreateInput, in task.StartInput) (task.View, error) {
	prefix := strings.TrimRight(string(group[:min(len(group), maxGroupPrefix)]), "-")
	create.Name = prefix + "-" + strings.ToLower(rand.Text()[:6])
	create.TTL = ""
	if create.IdleTimeout == "" {
		create.IdleTimeout = spawnIdleTimeout
	}
	if !slices.Contains(create.RemoteControl, in.Harness) {
		create.RemoteControl = append(slices.Clone(create.RemoteControl), in.Harness)
	}
	if !task.SameRepo(in.Repo, create.Repo) {
		create.Repo, create.Branch, create.Setup = in.Repo, "", ""
	}
	order := spawn.Order{Task: task.NewID(), Harness: in.Harness, Prompt: in.Prompt, Branch: in.Branch, Setup: create.Setup}
	create.Setup = ""
	setup, err := control.ParseSetup(create.Repo, create.Branch, "")
	if err != nil {
		return task.View{}, err
	}
	order.Dir = setup.Dir
	w, err := b.s.create(ctx, b.caller, create, &firstTask{order: order, spawned: control.Spawned{Task: order.Task}, group: group})
	if err != nil {
		return task.View{}, err
	}
	now := b.s.Now().UTC()
	return task.View{ID: w.Name + "." + string(order.Task), Workspace: w.Name, Harness: in.Harness, State: task.Queued,
		Created: now, Updated: now, Repo: create.Repo, Branch: in.Branch, Turns: 1, Progress: []string{stillStarting}}, nil
}

func (s *Service) placed(name workspace.Name, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.placing == nil {
		s.placing = map[workspace.Name]int{}
	}
	s.placing[name] += n
	left := s.placing[name]
	if left == 0 {
		delete(s.placing, name)
	}
	return left
}
