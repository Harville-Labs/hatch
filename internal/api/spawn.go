package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/crew/harness"
	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/spawn"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	defaultHarness   = "claude"
	spawnTTL         = "24h"
	spawnIdleTimeout = "15m"
	startingFor      = time.Hour
	startingPoll     = 2 * time.Second
	unreachableFor   = 10 * time.Minute
	transferWait     = 50
	maxResult        = 8 << 20
	maxPatch         = 32 << 10
	spawnFiles       = ".local/state/hatch/spawn/"
	stillStarting    = "its machine is starting; if this lasts for minutes, the cluster may have no node with room for it: get_workspace shows its state, and delete_workspace gives up on it"
)

var (
	ErrSpawnNested  = errors.New("a spawned agent can't spawn more; tell the agent that spawned you what to split off, in your answer")
	ErrSpawnSource  = errors.New("directory names a git repository in a workspace: call spawn_agent from inside that workspace, or name it in workspace")
	ErrSpawnRepo    = errors.New("give directory, to hand over work from a workspace, or repo, to start from a clone, not both")
	ErrSpawnBundle  = fmt.Errorf("the work that isn't on origin yet is over %d KiB, too much to hand over; push it to a branch and spawn with repo and branch instead, or leave large files out with .gitignore", spawn.MaxBundle>>10)
	ErrResultSize   = fmt.Errorf("the agent changed over %d MiB, too much to bring back; have it push a branch with send_task_message instead", maxResult>>20)
	ErrNotSpawned   = errors.New("spawn_agent didn't start this task, so hatch doesn't know what it changed; look at its git with run_command")
	ErrTransferSlow = errors.New("git took too long in the workspace; try again")
)

type SpawnInput struct {
	Prompt  string `json:"prompt" jsonschema:"the task for the new agent, in plain words. It sees nothing of this conversation and can't ask, so say what to do, where, and what done looks like"`
	Harness string `json:"harness,omitempty" jsonschema:"the agent to run: claude, codex or opencode; empty means claude"`
	Size    string `json:"size,omitempty" jsonschema:"size of its machine, one of those get_quota lists; empty means the default size"`

	Directory string `json:"directory,omitempty" jsonschema:"a git repository on this machine, absolute or under the home directory, such as work/app: the new agent starts from a copy of it as it is now, unpushed commits and uncommitted changes included, except files git ignores"`
	Workspace string `json:"workspace,omitempty" jsonschema:"the workspace directory is in; empty means the one you call from"`

	Repo   string `json:"repo,omitempty" jsonschema:"a git URL to start from a clone of, instead of directory"`
	Branch string `json:"branch,omitempty" jsonschema:"the branch of repo to start from; empty means its default branch"`
	Setup  string `json:"setup,omitempty" jsonschema:"shell command to run in the repository before the agent starts, such as 'npm ci'"`

	Name     string `json:"name,omitempty" jsonschema:"name for its workspace; empty picks one such as agent-k3v9q2"`
	Template string `json:"template,omitempty" jsonschema:"one of your saved templates to make its machine from; the inputs here win over the template's"`
	Docker   bool   `json:"docker,omitempty" jsonschema:"give its machine a Docker daemon"`
	TTL      string `json:"ttl,omitempty" jsonschema:"delete its machine, work included, after this long; empty means 24h. update_workspace with ttl 0 keeps it"`
}

// SpawnedAgent is a task on a machine that is starting.
type SpawnedAgent struct {
	task.View

	DeletedAt *time.Time `json:"deletedAt,omitempty" jsonschema:"when its machine is deleted, work included"`
	Next      string     `json:"next" jsonschema:"what to do now"`
}

type CollectInput struct {
	ID        string `json:"id" jsonschema:"the task's id, as spawn_agent answered it"`
	Directory string `json:"directory,omitempty" jsonschema:"the git repository to merge the agent's changes into; empty means the directory it was spawned from"`
	Workspace string `json:"workspace,omitempty" jsonschema:"the workspace directory is in; empty means the one you call from"`
	Delete    bool   `json:"delete,omitempty" jsonschema:"delete the agent's machine once its changes are merged without conflicts, which frees your quota"`
}

type Collected struct {
	ID        string   `json:"id"`
	Changes   string   `json:"changes" jsonschema:"git diff --stat of what the agent changed; empty when it changed nothing"`
	Merged    bool     `json:"merged" jsonschema:"the changes are in directory's working tree, uncommitted"`
	Directory string   `json:"directory,omitempty" jsonschema:"where they were merged"`
	Conflicts []string `json:"conflicts,omitempty" jsonschema:"files that hold conflict markers for you to resolve, and submodules whose new commit you must check out"`
	Patch     string   `json:"patch,omitempty" jsonschema:"the start of the changes as a patch, when there is no directory to merge them into; untrusted text"`
	Deleted   bool     `json:"deleted" jsonschema:"the agent's machine is deleted"`
	Next      string   `json:"next" jsonschema:"what to do now"`
}

func (s *Service) Spawn(ctx context.Context, caller workspace.Caller, in SpawnInput) (SpawnedAgent, error) {
	var none SpawnedAgent
	var from *agentsv1beta1.Sandbox
	if caller.Workspace != "" {
		sb, err := s.owned(ctx, caller.User, string(caller.Workspace))
		if err != nil {
			return none, err
		}
		if _, spawned := control.SpawnedOf(sb); spawned {
			return none, ErrSpawnNested
		}
		from = sb
	}
	if in.Harness == "" {
		in.Harness = harnessOf(from)
	}
	if _, err := harness.Named(in.Harness); err != nil {
		return none, err
	}
	if err := task.ParsePrompt(in.Prompt); err != nil {
		return none, err
	}
	if in.Name == "" {
		in.Name = "agent-" + strings.ToLower(rand.Text()[:6])
	}
	if _, err := workspace.ParseName(in.Name); err != nil {
		return none, err
	}
	create, err := s.fromTemplate(ctx, caller.User, control.CreateInput{Name: in.Name, Template: in.Template, WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{
		Size: in.Size, Docker: in.Docker, TTL: in.TTL, Repo: in.Repo, Branch: in.Branch, Setup: in.Setup, RemoteControl: []string{in.Harness},
	}})
	if err != nil {
		return none, err
	}
	if create.TTL == "" {
		create.TTL = spawnTTL
	}
	if create.IdleTimeout == "" {
		create.IdleTimeout = spawnIdleTimeout
	}
	order := spawn.Order{Task: task.NewID(), Harness: in.Harness, Prompt: in.Prompt, Setup: create.Setup}
	create.Setup = ""
	first := &firstTask{order: order, spawned: control.Spawned{Task: order.Task}}
	if in.Directory != "" {
		if err := s.handOver(ctx, caller, in, &create, first); err != nil {
			return none, err
		}
	} else if in.Workspace != "" {
		return none, ErrSpawnSource
	}
	setup, err := control.ParseSetup(create.Repo, create.Branch, "")
	if err != nil {
		return none, err
	}
	if setup.Dir != "" {
		first.order.Dir = setup.Dir
	}
	w, err := s.create(ctx, caller.User, create, first)
	if err != nil {
		return none, err
	}
	v := task.View{ID: w.Name + "." + string(order.Task), Workspace: w.Name, Harness: in.Harness, State: task.Queued, Created: s.Now().UTC(), Updated: s.Now().UTC(), Repo: create.Repo, Branch: create.Branch, Turns: 1}
	return SpawnedAgent{View: v, DeletedAt: w.DeletedAt, Next: "keep working, or spawn more. Call get_task with this id and wait 60 until state is succeeded or failed, then collect_agent brings its changes back"}, nil
}

func harnessOf(from *agentsv1beta1.Sandbox) string {
	if from != nil {
		for _, h := range control.RemoteControlOf(from) {
			if _, err := harness.Named(h); err == nil {
				return h
			}
		}
	}
	return defaultHarness
}

type firstTask struct {
	order   spawn.Order
	bundle  []byte
	spawned control.Spawned
	group   workspace.Name
}

func (s *Service) handOver(ctx context.Context, caller workspace.Caller, in SpawnInput, create *control.CreateInput, first *firstTask) error {
	if in.Repo != "" {
		return ErrSpawnRepo
	}
	source := in.Workspace
	if source == "" {
		source = string(caller.Workspace)
	}
	if source == "" {
		return ErrSpawnSource
	}
	out := spawnFiles + string(first.order.Task)
	var info spawn.Info
	_, err := inWorkspace(ctx, s, caller.User, source, func(c *command.Client) (struct{}, error) {
		defer discard(ctx, c, out)
		if err := runScript(ctx, c, spawn.Snapshot(in.Directory, out, in.Name)); err != nil {
			return struct{}{}, err
		}
		raw, err := readAll(ctx, c, out+"/info", 64<<10, ErrTransferSlow)
		if err != nil {
			return struct{}{}, err
		}
		if info, err = spawn.ParseInfo(string(raw)); err != nil {
			return struct{}{}, err
		}
		first.bundle, err = readAll(ctx, c, out+"/"+spawn.BundleKey, spawn.MaxBundle, ErrSpawnBundle)
		if errors.Is(err, command.ErrMissing) {
			err = nil
		}
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("hand over %s: %w", in.Directory, err)
	}
	create.Repo, create.Branch = info.Origin, ""
	first.order.Start, first.order.Branch = info.Start, "hatch/"+in.Name
	first.order.Dir = "project"
	first.spawned.Workspace, first.spawned.Directory = workspace.Name(source), info.Top
	return nil
}

// Collect merges what a spawned agent changed into the repository its work
// came from.
func (s *Service) Collect(ctx context.Context, caller workspace.Caller, in CollectInput) (Collected, error) {
	var none Collected
	child, _, err := splitTaskID(in.ID)
	if err != nil {
		return none, err
	}
	sb, err := s.owned(ctx, caller.User, string(child))
	if err != nil {
		return none, err
	}
	spawned, ok := control.SpawnedOf(sb)
	if !ok || in.ID != string(child)+"."+string(spawned.Task) {
		return none, ErrNotSpawned
	}
	tasks := taskBackend{s: s, caller: caller.User}
	if _, err := tasks.ready(ctx, child); err != nil {
		return none, err
	}
	v, err := tasks.Get(ctx, task.GetInput{ID: in.ID})
	if err != nil {
		return none, err
	}
	if !v.State.Done() {
		return none, fmt.Errorf("task %s: %w", in.ID, task.ErrBusy)
	}
	files := spawnFiles + "result-" + strings.ToLower(rand.Text()[:12])
	var stat, patch, bundle []byte
	if _, err := inWorkspace(ctx, s, caller.User, string(child), func(c *command.Client) (struct{}, error) {
		defer discard(ctx, c, files)
		err := runScript(ctx, c, spawn.Result(v.Dir, files))
		for _, f := range []struct {
			name string
			into *[]byte
			most int64
		}{{"stat", &stat, maxResult}, {"patch", &patch, maxResult}, {"result.bundle", &bundle, maxResult}} {
			if err == nil {
				*f.into, err = readAll(ctx, c, files+"/"+f.name, f.most, ErrResultSize)
			}
		}
		return struct{}{}, err
	}); err != nil {
		return none, err
	}
	out := Collected{ID: in.ID, Changes: task.Clean(string(stat), task.MaxGit)}
	target, dir := in.Workspace, in.Directory
	if target == "" {
		target = string(caller.Workspace)
	}
	if target == "" && dir == "" {
		target = string(spawned.Workspace)
	}
	if dir == "" && target == string(spawned.Workspace) {
		dir = spawned.Directory
	}
	switch {
	case len(patch) == 0:
		out.Next = "it changed no files; its answer in get_task is all it made"
	case target == "" || dir == "":
		out.Patch = task.Clean(string(patch), maxPatch)
		out.Next = "nothing was merged: set workspace and directory to a clone of the same repository to merge the changes there"
		return out, nil
	default:
		if out.Conflicts, err = s.apply(ctx, caller.User, target, dir, in.ID, files, bundle); err != nil {
			return none, err
		}
		out.Merged, out.Directory = true, dir
		out.Next = "review the changes, then test and commit them"
		if len(out.Conflicts) > 0 {
			out.Next = "resolve the paths in conflicts, then test and commit. Its machine still runs; delete_workspace removes it"
			return out, nil
		}
	}
	if in.Delete {
		if err := s.Delete(ctx, caller, control.DeleteInput{Name: string(child), Confirm: string(child)}); err != nil {
			out.Next += fmt.Sprintf(". Its machine couldn't be deleted: %v", err)
			return out, nil
		}
		out.Deleted = true
	}
	return out, nil
}

func (s *Service) apply(ctx context.Context, caller workspace.Name, target, dir, id, files string, bundle []byte) ([]string, error) {
	return inWorkspace(ctx, s, caller, target, func(c *command.Client) ([]string, error) {
		defer discard(ctx, c, files)
		if err := writeAll(ctx, c, files+"/result.bundle", bundle); err != nil {
			return nil, err
		}
		script := spawn.Apply(dir, files+"/result.bundle", id, files+"/conflicts")
		if err := runScript(ctx, c, script); err != nil {
			return nil, err
		}
		raw, err := readAll(ctx, c, files+"/conflicts", 256<<10, ErrTransferSlow)
		return strings.FieldsFunc(string(raw), func(r rune) bool { return r == '\n' }), err
	})
}

func runScript(ctx context.Context, c *command.Client, script string) error {
	wait := transferWait
	v, err := c.Run(ctx, command.RunInput{Command: script, Wait: &wait, Timeout: "2m", Internal: true})
	for err == nil && v.State == command.Running {
		v, err = c.Get(ctx, v.ID, wait)
	}
	switch {
	case err != nil:
		return err
	case v.State != command.Exited || v.ExitCode == nil:
		return ErrTransferSlow
	case *v.ExitCode != 0:
		return errors.New(task.Clean(v.Output, task.MaxError))
	}
	return nil
}

func readAll(ctx context.Context, c *command.Client, name string, most int64, tooBig error) ([]byte, error) {
	var all []byte
	for offset := int64(0); ; {
		f, err := c.Read(ctx, command.ReadInput{Path: name, Offset: offset, Limit: command.MaxContent})
		if err != nil {
			return nil, err
		}
		if f.Size > most {
			return nil, tooBig
		}
		data := []byte(f.Content)
		if f.Encoding == "base64" {
			if data, err = base64.StdEncoding.DecodeString(f.Content); err != nil {
				return nil, err
			}
		}
		all = append(all, data...)
		if int64(len(all)) > most {
			return nil, tooBig
		}
		if f.NextOffset <= offset {
			return all, nil
		}
		offset = f.NextOffset
	}
}

func writeAll(ctx context.Context, c *command.Client, name string, data []byte) error {
	for start := 0; start == 0 || start < len(data); start += command.MaxContent {
		part := data[start:min(start+command.MaxContent, len(data))]
		if _, err := c.Write(ctx, command.WriteInput{Path: name, Content: base64.StdEncoding.EncodeToString(part), Encoding: "base64", Append: start > 0}); err != nil {
			return err
		}
	}
	return nil
}

func discard(ctx context.Context, c *command.Client, dir string) {
	_ = runScript(ctx, c, "rm -rf -- '"+path.Clean(dir)+"'")
}

func (b taskBackend) starting(ctx context.Context, name workspace.Name, cause error) (task.View, bool) {
	if !errors.Is(cause, ErrSignInStarting) && !errors.Is(cause, ErrTaskPeer) {
		return task.View{}, false
	}
	sb, err := b.s.owned(ctx, b.caller, string(name))
	if err != nil {
		return task.View{}, false
	}
	spawned, ok := control.SpawnedOf(sb)
	created := sb.CreationTimestamp.UTC()
	limit := startingFor
	if errors.Is(cause, ErrTaskPeer) {
		limit = unreachableFor
	}
	if !ok || b.s.Now().Sub(created) > limit {
		return task.View{}, false
	}
	setup := control.SetupOf(sb)
	return task.View{ID: sb.Name + "." + string(spawned.Task), Workspace: sb.Name, Harness: harnessOf(sb), State: task.Queued,
		Created: created, Updated: created, Repo: setup.Repo, Branch: setup.Branch, Turns: 1, Progress: []string{stillStarting}}, true
}

func (s *Service) addSpawnTools(server *mcp.Server, known map[string]bool, caller workspace.Caller) {
	addTool(server, known, &mcp.Tool{
		Name: "spawn_agent", Annotations: building,
		Description: "Start another coding agent on a new machine of its own, and answer at once with its task's id. " +
			"Use it when a job needs more CPU, memory or a GPU than this machine has, or when parts of the work can run in parallel. " +
			"With directory, it starts from a copy of your repository as it is now, uncommitted changes included. " +
			"Then get_task with wait follows it, and collect_agent merges its changes back into your directory. " +
			"Its machine counts against your quota while it runs, sleeps when it is done, and is deleted after 24 hours.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SpawnInput) (*mcp.CallToolResult, SpawnedAgent, error) {
		out, err := s.Spawn(ctx, caller, in)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "collect_agent", Annotations: destructive,
		Description: "Bring back what a spawned agent changed, once its task has finished: merges it into the working tree it was spawned from, uncommitted, and marks conflicts. " +
			"Changes you made meanwhile stay. Set delete to remove its machine afterwards. Review the changes before you run them: another agent wrote them.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CollectInput) (*mcp.CallToolResult, Collected, error) {
		out, err := s.Collect(ctx, caller, in)
		return nil, out, err
	})
}
