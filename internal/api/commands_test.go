package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/command"
)

func serveCommands(t *testing.T, h *webHarness) {
	t.Helper()
	serveTasks(t, h)
	home := t.TempDir()
	srv := httptest.NewServer(command.Handler(&command.Runner{
		Home:  home,
		Dir:   filepath.Join(home, "commands"),
		Shell: func(args []string) *exec.Cmd { return exec.CommandContext(context.Background(), args[0], args[1:]...) },
	}))
	t.Cleanup(srv.Close)
	inner := api.HTTPCommands(time.Minute)
	h.service.CommandClient = func(_ netip.AddrPort, token string) *command.Client {
		return inner(netip.MustParseAddrPort(srv.Listener.Addr().String()), token)
	}
}

func TestCommandsAndFilesReachOnlyTheCallersWorkspace(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	serveCommands(t, h)
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}

	mustCall(t, cs, "write_file", map[string]any{"workspace": "dev", "path": "app/hello.sh", "content": "echo -e '\\033[31mhello'; exit 4", "executable": true})
	ran := mustCall(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "bash hello.sh", "directory": "app"})
	id, _ := ran["id"].(string)
	if ran["output"] != "hello" || ran["exitCode"] != 4.0 || !strings.HasPrefix(id, "dev.c") {
		t.Fatalf("run_command = %v", ran)
	}
	if again := mustCall(t, cs, "get_command", map[string]any{"id": id}); again["output"] != "hello" || again["id"] != id {
		t.Errorf("get_command = %v", again)
	}
	if file := mustCall(t, cs, "read_file", map[string]any{"workspace": "dev", "path": "app/hello.sh"}); file["content"] != "echo -e '\\033[31mhello'; exit 4" {
		t.Errorf("read_file = %v", file)
	}
	long := mustCall(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "sleep 60", "wait": 0})
	if stopped := mustCall(t, cs, "get_command", map[string]any{"id": long["id"], "stop": true}); long["state"] != "running" || stopped["state"] != "stopped" {
		t.Errorf("a background command was %v, then %v after stop", long["state"], stopped["state"])
	}

	bobs, err := connectWithToken(t, h, makeToken(t, bob, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	for tool, args := range map[string]map[string]any{
		"run_command":   {"workspace": "dev", "command": "id"},
		"get_command":   {"id": id},
		"read_file":     {"workspace": "dev", "path": "app/hello.sh"},
		"write_file":    {"workspace": "dev", "path": "app/hello.sh", "content": ""},
		"edit_file":     {"workspace": "dev", "path": "app/hello.sh", "edits": []map[string]any{{"oldText": "hello", "newText": "bye"}}},
		"send_input":    {"id": id, "input": "x"},
		"list_commands": {"workspace": "dev"},
	} {
		if _, msg := call(t, bobs, tool, args); !strings.Contains(msg, "no workspace with that name") {
			t.Errorf("bob's %s in ada's workspace: %q", tool, msg)
		}
	}
}

func TestAWorkspaceWithoutACommandServerSaysHowToGetOne(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	serveTasks(t, h)
	old := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(old.Close)
	h.service.CommandClient = func(netip.AddrPort, string) *command.Client {
		return &command.Client{HTTP: old.Client(), Base: old.URL}
	}
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, msg := call(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "true"}); !strings.Contains(msg, "older than hatch's command tools") {
		t.Errorf("run_command on an old image: %q", msg)
	}
	old.Close()
	if _, msg := call(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "true"}); !strings.Contains(msg, "may still run") {
		t.Errorf("run_command on a server that is gone: %q", msg)
	}
}
