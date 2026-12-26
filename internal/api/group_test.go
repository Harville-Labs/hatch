package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/spawn"
)

func TestStartTaskSpreadsOverAGroupsMachinesAndReusesThem(t *testing.T) {
	m := newMachines(t)
	ada := m.h.connect(t, "ada")
	mustCall(t, ada, "save_template", map[string]any{"name": "backend", "image": image, "size": "small", "ttl": "8h", "repo": "https://github.com/o/app.git", "setup": "npm ci"})
	start := func(args map[string]any) (string, string) {
		t.Helper()
		in := map[string]any{"group": "backend", "harness": "codex", "prompt": "go", "machines": 2}
		for k, v := range args {
			in[k] = v
		}
		got := mustCall(t, ada, "start_task", in)
		ws, _ := got["workspace"].(string)
		state, _ := got["state"].(string)
		return ws, state
	}
	sandboxes := m.h.sandbox.AgentsV1beta1().Sandboxes(namespace)

	first, state := start(map[string]any{"branch": "fix-1"})
	if !strings.HasPrefix(first, "backend-") || state != "queued" {
		t.Fatalf("the first task went to %q, %s; want a new machine that starts", first, state)
	}
	sb, err := sandboxes.Get(context.Background(), first, metav1.GetOptions{})
	if err != nil || sb.Spec.ShutdownTime != nil {
		t.Errorf("a group's machine expires: %v, %v", sb.Spec.Lifecycle, err)
	}
	var order spawn.Order
	if err := json.Unmarshal(m.order(t, first).Data[spawn.OrderKey], &order); err != nil {
		t.Fatal(err)
	}
	if order.Dir != "app" || order.Branch != "fix-1" || order.Setup != "npm ci" || order.Harness != "codex" {
		t.Errorf("the machine's first task = %+v", order)
	}

	one, two := &taskServer{tasks: map[string]task.View{}}, &taskServer{tasks: map[string]task.View{}}
	m.boot(t, first, "10.0.0.11", t.TempDir(), one)
	if again, _ := start(nil); again != first {
		t.Errorf("with %s free, the task went to %s", first, again)
	}
	if len(one.started) != 1 || one.started[0].Repo != "https://github.com/o/app.git" || one.started[0].Group != "" {
		t.Errorf("the free machine was asked to start %+v", one.started)
	}
	second, _ := start(nil)
	if second == first {
		t.Fatal("a busy machine got a second task while the group could grow")
	}
	m.boot(t, second, "10.0.0.12", t.TempDir(), two)
	if next, _ := start(nil); next != second {
		t.Errorf("the task went to %s, want the free %s", next, second)
	}
	start(nil)
	start(nil)
	if a, b := len(one.started), len(two.started); a+b != 4 {
		t.Errorf("at its size the group's machines got %d and %d tasks, want 4 in all", a, b)
	}

	clear(one.tasks)
	sb, _ = sandboxes.Get(context.Background(), first, metav1.GetOptions{})
	sb.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	if _, err := sandboxes.Update(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if woke, _ := start(nil); woke != first {
		t.Errorf("the task went to %s, want the sleeping %s woken", woke, first)
	}
	if list, _ := sandboxes.List(context.Background(), metav1.ListOptions{}); len(list.Items) != 2 {
		t.Errorf("a group of 2 has %d machines", len(list.Items))
	}
}

func TestAGroupQueuesOnAMachineThatDoesNotAnswerYet(t *testing.T) {
	m := newMachines(t)
	ada := m.h.connect(t, "ada")
	mustCall(t, ada, "save_template", map[string]any{"name": "one", "image": image, "size": "small", "repo": "ssh://git@github.com/o/app.git"})
	args := map[string]any{"group": "one", "harness": "codex", "prompt": "go", "machines": 1}
	name, _ := mustCall(t, ada, "start_task", args)["workspace"].(string)

	m.h.service.TaskStartWait = 100 * time.Millisecond
	_, errText := call(t, ada, "start_task", args)
	if !strings.Contains(errText, name) || !strings.Contains(errText, api.ErrTaskNotReady.Error()) {
		t.Errorf("with its only machine starting, the task got %q; want it to wait for %s", errText, name)
	}

	args["harness"] = "opencode"
	if _, errText := call(t, ada, "start_task", args); !strings.Contains(errText, api.ErrGroupFull.Error()) {
		t.Errorf("with the group's one machine running another harness: %q", errText)
	}
}

func TestAGroupQueuesOnABusyMachineOnceTheQuotaIsFull(t *testing.T) {
	m := newMachines(t)
	ada := m.h.connect(t, "ada")
	mustCall(t, ada, "save_template", map[string]any{"name": "big", "image": image, "size": "small"})
	args := map[string]any{"group": "big", "harness": "codex", "prompt": "go"}
	names := map[string]bool{}
	for i := range 40 {
		got, errText := call(t, ada, "start_task", args)
		if errText != "" {
			t.Fatalf("task %d was refused, not queued: %s", i, errText)
		}
		name, _ := got["workspace"].(string)
		if names[name] {
			return
		}
		names[name] = true
		m.boot(t, name, "10.0.1."+string(rune('1'+i%9)), t.TempDir(), &taskServer{tasks: map[string]task.View{"tabcdefghijkl": {ID: "tabcdefghijkl", State: "running"}}})
	}
	t.Errorf("40 tasks made %d machines and the quota never held", len(names))
}

func TestStartTaskRefusesAGroupItCannotRun(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	for want, args := range map[string]map[string]any{
		"no template of that name":      {"group": "nope"},
		api.ErrGroupOrWorkspace.Error(): {"group": "x", "workspace": "dev"},
		"machines needs a group":        {"workspace": "dev", "machines": 2},
	} {
		args["harness"], args["prompt"] = "codex", "go"
		if _, errText := call(t, ada, "start_task", args); !strings.Contains(errText, want) {
			t.Errorf("start_task %v = %q, want %q", args, errText, want)
		}
	}
}
