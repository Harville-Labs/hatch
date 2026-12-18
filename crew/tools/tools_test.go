package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/crew/task"
)

type fake struct{ started task.StartInput }

func (f *fake) Start(_ context.Context, in task.StartInput) (task.View, error) {
	f.started = in
	return task.View{ID: "tabc", State: task.Queued, Harness: in.Harness}, nil
}
func (f *fake) Get(_ context.Context, in task.GetInput) (task.View, error) {
	return task.View{ID: in.ID, State: task.Succeeded, Answer: "done"}, nil
}
func (f *fake) List(context.Context, task.ListInput) (task.List, error) { return task.List{}, nil }
func (f *fake) Send(_ context.Context, in task.SendInput) (task.View, error) {
	return task.View{ID: in.ID, State: task.Queued, Turns: 2}, nil
}
func (f *fake) Cancel(_ context.Context, in task.IDInput) (task.View, error) {
	return task.View{ID: in.ID, State: task.Cancelled}, nil
}

func connect(t *testing.T, b Backend, workspaces bool) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := NewServer(b, "test", workspaces).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func TestLocalStartTaskTakesNoWorkspace(t *testing.T) {
	f := &fake{}
	cs := connect(t, f, false)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		schema, _ := json.Marshal(tool.InputSchema)
		if tool.Name == "start_task" && strings.Contains(string(schema), "workspace") {
			t.Errorf("start_task's schema names a workspace: %s", schema)
		}
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "start_task", Arguments: map[string]any{"harness": "claude", "prompt": "fix it"}})
	if err != nil || res.IsError {
		t.Fatalf("start_task: %v %+v", err, res)
	}
	if f.started.Prompt != "fix it" || f.started.Workspace != "" {
		t.Errorf("backend got %+v", f.started)
	}
}

func TestEveryTaskToolAnswersStructuredContent(t *testing.T) {
	cs := connect(t, &fake{}, true)
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"start_task", map[string]any{"workspace": "ws", "harness": "codex", "prompt": "x"}},
		{"get_task", map[string]any{"id": "tabc", "wait": 5}},
		{"list_tasks", map[string]any{}},
		{"send_task_message", map[string]any{"id": "tabc", "prompt": "more"}},
		{"cancel_task", map[string]any{"id": "tabc"}},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: call.name, Arguments: call.args})
		if err != nil || res.IsError || res.StructuredContent == nil {
			t.Errorf("%s: %v %+v", call.name, err, res)
		}
	}
}
