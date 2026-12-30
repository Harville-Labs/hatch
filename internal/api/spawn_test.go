package api_test

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/crew/taskhttp"
	"github.com/Harville-Labs/hatch/crew/tools"
	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/spawn"
)

type doneTasks struct {
	*task.Store
	dir string
}

func done(t *testing.T, dir string) doneTasks {
	return doneTasks{Store: &task.Store{Dir: t.TempDir()}, dir: dir}
}

func (d doneTasks) Get(_ context.Context, in task.GetInput) (task.View, error) {
	return task.View{ID: in.ID, Harness: "claude", State: task.Succeeded, Dir: d.dir, Answer: "done"}, nil
}

type machines struct {
	h        *harness
	commands map[string]netip.AddrPort
	tasks    map[string]netip.AddrPort
}

func newMachines(t *testing.T) *machines {
	t.Helper()
	m := &machines{h: newHarness(t), commands: map[string]netip.AddrPort{}, tasks: map[string]netip.AddrPort{}}
	commands, tasks := api.HTTPCommands(time.Minute), api.HTTPTasks(5*time.Second)
	m.h.service.CommandClient = func(a netip.AddrPort, token string) *command.Client {
		return commands(m.commands[a.Addr().String()], token)
	}
	m.h.service.TaskClient = func(a netip.AddrPort, token string) tools.Backend {
		return tasks(m.tasks[a.Addr().String()], token)
	}
	return m
}

func (m *machines) boot(t *testing.T, name, ip, home string, tasks tools.Backend) {
	t.Helper()
	c := httptest.NewServer(command.Handler(&command.Runner{
		Home: home, Dir: filepath.Join(home, ".commands"),
		Shell: func(args []string) *exec.Cmd { return exec.CommandContext(context.Background(), args[0], args[1:]...) },
	}))
	t.Cleanup(c.Close)
	s := httptest.NewServer(taskhttp.Handler(tasks))
	t.Cleanup(s.Close)
	m.commands[ip] = netip.MustParseAddrPort(c.Listener.Addr().String())
	m.tasks[ip] = netip.MustParseAddrPort(s.Listener.Addr().String())
	startPod(t, m.h.sandbox, m.h.kube, name, ip)
}

func (m *machines) order(t *testing.T, name string) *corev1.Secret {
	t.Helper()
	secret, err := m.h.kube.CoreV1().Secrets(namespace).Get(context.Background(), "hatch-mcp-"+name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func shell(t *testing.T, dir, script string) string {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v: %s", script, err, out)
	}
	return string(out)
}

func TestAnAgentSpawnsAnotherOnItsOwnMachineAndCollectsItsWork(t *testing.T) {
	m := newMachines(t)
	mustCall(t, m.h.connect(t, "ada"), "create_workspace", map[string]any{"name": "dev", "image": image, "size": "small"})
	home, away := t.TempDir(), t.TempDir()
	shell(t, home, "git init -q -b main app && cd app && printf 'one\\ntwo\\nthree\\n' >list && git add -A && git commit -qm first && sed -i s/one/ONE/ list")
	m.boot(t, "dev", "10.0.0.9", home, done(t, ""))

	dev := m.h.connect(t, "ada/dev")
	spawned := mustCall(t, dev, "spawn_agent", map[string]any{"prompt": "fix three", "directory": "app", "name": "helper", "size": "small", "setup": "true"})
	id, _ := spawned["id"].(string)
	if !strings.HasPrefix(id, "helper.t") || spawned["state"] != "queued" || spawned["deletedAt"] == nil {
		t.Fatalf("spawn_agent = %v", spawned)
	}
	sb, err := m.h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "helper", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Spec.ShutdownPolicy == nil || *sb.Spec.ShutdownPolicy != agentsv1beta1.ShutdownPolicyDelete || sb.Annotations["hatch.harville.dev/idle-timeout"] != "15m" {
		t.Errorf("a spawned machine isn't cleaned up: %v %v", sb.Spec.Lifecycle, sb.Annotations)
	}
	mustCall(t, dev, "update_workspace", map[string]any{"name": "helper", "ttl": "48h"})
	if sb, err = m.h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "helper", metav1.GetOptions{}); err != nil {
		t.Fatal(err)
	}
	if *sb.Spec.ShutdownPolicy != agentsv1beta1.ShutdownPolicyDelete {
		t.Error("a longer ttl keeps a spawned machine's disk forever")
	}
	sb.CreationTimestamp = metav1.Now()
	if _, err := m.h.sandbox.AgentsV1beta1().Sandboxes(namespace).Update(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := mustCall(t, dev, "get_task", map[string]any{"id": id}); got["state"] != "queued" || got["progress"] == nil {
		t.Errorf("get_task while the machine starts = %v", got)
	}
	if got := toJSON(t, mustCall(t, dev, "list_tasks", nil)); !strings.Contains(got, id) {
		t.Errorf("list_tasks leaves out a task whose machine starts: %s", got)
	}

	mcp := t.TempDir()
	for name, data := range m.order(t, "helper").Data {
		if err := os.WriteFile(filepath.Join(mcp, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(away, ".local", "bin")
	shell(t, away, "mkdir -p '"+bin+"' && printf '#!/bin/sh\\n' >'"+bin+"/claude' && chmod +x '"+bin+"/claude'")
	sh := func(ctx context.Context, args []string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Dir = away
		return cmd
	}
	store := &task.Store{Dir: filepath.Join(away, "tasks"), Work: filepath.Join(away, "work"), Launch: func(task.ID) *exec.Cmd {
		return sh(context.Background(), []string{"true"})
	}}
	start, err := spawn.Machine{Dir: mcp, Home: away, State: os.DirFS(away), Tasks: store, Shell: sh}.Hold()
	if err != nil || start == nil {
		t.Fatalf("the machine found no order: %v", err)
	}
	if err := start(context.Background()); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(away, "work", "project")
	shell(t, work, "grep -q ONE list && sed -i s/three/THREE/ list")
	m.boot(t, "helper", "10.0.0.10", away, done(t, work))

	if _, errText := call(t, m.h.connect(t, "ada/helper"), "spawn_agent", map[string]any{"prompt": "more"}); !strings.Contains(errText, api.ErrSpawnNested.Error()) {
		t.Errorf("a spawned agent spawned another: %q", errText)
	}
	got := mustCall(t, dev, "collect_agent", map[string]any{"id": id, "delete": true})
	if got["merged"] != true || got["deleted"] != true || !strings.Contains(toJSON(t, got["changes"]), "list") {
		t.Errorf("collect_agent = %v", got)
	}
	if list := shell(t, home, "cat app/list"); list != "ONE\ntwo\nTHREE\n" {
		t.Errorf("list = %q; want both agents' changes", list)
	}
	if left := shell(t, home, "find .local -type f; git -C app log --oneline | wc -l"); strings.TrimSpace(left) != "1" {
		t.Errorf("files or commits left behind: %s", left)
	}
}

func TestSpawnAgentRefusesWhatItCannotHandOver(t *testing.T) {
	m := newMachines(t)
	ada := m.h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "size": "small"})
	home := t.TempDir()
	shell(t, home, "git init -q big && head -c 1000000 /dev/urandom >big/blob")
	m.boot(t, "dev", "10.0.0.9", home, done(t, ""))
	dev := m.h.connect(t, "ada/dev")
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"too big":      {map[string]any{"prompt": "x", "directory": "big"}, api.ErrSpawnBundle.Error()},
		"no repo":      {map[string]any{"prompt": "x", "directory": "nowhere"}, "isn't a git repository"},
		"both sources": {map[string]any{"prompt": "x", "directory": "big", "repo": "https://example.com/o/r.git"}, api.ErrSpawnRepo.Error()},
		"others'":      {map[string]any{"prompt": "x", "directory": "big", "workspace": "theirs"}, "no workspace with that name"},
	} {
		if _, errText := call(t, dev, "spawn_agent", tc.args); !strings.Contains(errText, tc.want) {
			t.Errorf("%s: %q, want %q", name, errText, tc.want)
		}
	}
	if _, errText := call(t, ada, "spawn_agent", map[string]any{"prompt": "x", "directory": "big"}); !strings.Contains(errText, api.ErrSpawnSource.Error()) {
		t.Errorf("a directory without a workspace: %q", errText)
	}
	if got := toJSON(t, mustCall(t, ada, "list_workspaces", nil)); strings.Contains(got, "agent-") {
		t.Errorf("a refused spawn left a workspace: %s", got)
	}
	if ran := mustCall(t, dev, "list_commands", map[string]any{"workspace": "dev"})["commands"].([]any); len(ran) != 0 {
		t.Errorf("list_commands shows hatch's own scripts: %v", ran)
	}
}
