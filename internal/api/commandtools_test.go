package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/internal/command"
)

func commandHarness(t *testing.T) (*webHarness, *browser, *mcp.ClientSession) {
	t.Helper()
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	serveCommands(t, h)
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	return h, ada, cs
}

func TestAnAgentWorksInAWorkspaceOverMCPAlone(t *testing.T) {
	_, _, cs := commandHarness(t)
	mustCall(t, cs, "write_file", map[string]any{"workspace": "dev", "path": "main.py", "content": "one\ntwo\nthree\n"})
	edited := mustCall(t, cs, "edit_file", map[string]any{"workspace": "dev", "path": "main.py", "edits": []map[string]any{{"oldText": "two", "newText": "2"}}})
	if edited["excerpt"] != "1\tone\n2\t2\n3\tthree\n" || edited["replacements"] != 1.0 {
		t.Errorf("edit_file = %v", edited)
	}
	if lines := mustCall(t, cs, "read_file", map[string]any{"workspace": "dev", "path": "main.py", "line": 2, "lines": 1}); lines["content"] != "2\n" || lines["nextLine"] != 3.0 {
		t.Errorf("read_file by line = %v", lines)
	}
	if _, msg := call(t, cs, "read_file", map[string]any{"workspace": "dev", "path": "main.py", "line": 2, "limit": 1}); !strings.Contains(msg, "not both") {
		t.Errorf("read_file by line and limit: %q", msg)
	}

	repl := mustCall(t, cs, "run_command", map[string]any{"workspace": "dev", "terminal": true, "waitFor": "name\\? $", "command": `read -p "name? " n; printf '  \033[32mhi %s\033[0m\n' "$n"; read -p 'more? ' m`})
	if repl["matched"] != true || repl["state"] != "running" {
		t.Fatalf("run_command with a terminal = %v", repl)
	}
	typed := mustCall(t, cs, "send_input", map[string]any{"id": repl["id"], "input": "ada", "enter": true, "waitFor": "more"})
	if typed["output"] != "ada\n  hi ada\nmore? " || typed["matched"] != true || typed["id"] != repl["id"] {
		t.Errorf("send_input = %v; want the new output with its space kept", typed)
	}
	if again := mustCall(t, cs, "send_input", map[string]any{"id": repl["id"], "input": "x", "since": repl["nextOffset"], "waitFor": "x"}); again["output"] != "ada\n  hi ada\nmore? x" {
		t.Errorf("send_input with since = %v; want all output after it", again)
	}
	ended := mustCall(t, cs, "send_input", map[string]any{"id": repl["id"], "key": "ctrl-c"})
	if rest := mustCall(t, cs, "get_command", map[string]any{"id": repl["id"], "since": ended["nextOffset"], "wait": 5}); rest["output"] != "" {
		t.Errorf("get_command since the end = %v", rest)
	}
	if _, msg := call(t, cs, "send_input", map[string]any{"id": repl["id"], "key": "hyper"}); !strings.Contains(msg, "ctrl-c") {
		t.Errorf("send_input with an unknown key: %q; want the keys it may be", msg)
	}

	fed := mustCall(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "cat; echo oops >&2", "stdin": "fed", "separateStderr": true})
	if fed["output"] != "fed" || fed["stderr"] != "oops" {
		t.Errorf("run_command with stdin = %v", fed)
	}
	list := mustCall(t, cs, "list_commands", map[string]any{"workspace": "dev"})["commands"].([]any)
	if newest := list[0].(map[string]any); len(list) != 2 || newest["id"] != fed["id"] || newest["exitCode"] != 0.0 {
		t.Errorf("list_commands = %v; want the newest first", list)
	}
}

func TestAnAnswerFitsWhatAClientShows(t *testing.T) {
	_, _, cs := commandHarness(t)
	angles := strings.Repeat("<", 200_000)
	mustCall(t, cs, "write_file", map[string]any{"workspace": "dev", "path": "angles", "content": angles})
	for tool, args := range map[string]map[string]any{
		"read_file":   {"workspace": "dev", "path": "angles"},
		"run_command": {"workspace": "dev", "command": "cat angles; cat angles >&2", "separateStderr": true},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v, %v", tool, res, err)
		}
		if text := res.Content[0].(*mcp.TextContent).Text; len(text) > 50_000 || len(text) < 30_000 {
			t.Errorf("%s answers %d characters, want most of what fits in 50000", tool, len(text))
		}
	}
}

func TestASleepingWorkspacesCommandsSayHowToReadThem(t *testing.T) {
	_, _, cs := commandHarness(t)
	ran := mustCall(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "true"})
	mustCall(t, cs, "sleep_workspace", map[string]any{"name": "dev"})
	for tool, args := range map[string]map[string]any{"get_command": {"id": ran["id"]}, "send_input": {"id": ran["id"], "input": "x"}, "list_commands": {"workspace": "dev"}} {
		if _, msg := call(t, cs, tool, args); !strings.Contains(msg, "wake_workspace it with wait, then call this again") {
			t.Errorf("%s in a sleeping workspace: %q", tool, msg)
		}
	}
	if ws := mustCall(t, cs, "get_workspace", map[string]any{"name": "dev"}); ws["state"] == "running" {
		t.Errorf("reading its commands woke the workspace: %v", ws["state"])
	}
}

func oldServer(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var ran []string
	answer := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	view := func(w http.ResponseWriter, _ *http.Request) {
		code := 0
		answer(w, command.View{ID: "cold", State: command.Exited, ExitCode: &code, Output: "ok"})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /commands", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Command string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		ran = append(ran, in.Command)
		view(w, r)
	})
	mux.HandleFunc("GET /commands/{id}", view)
	mux.HandleFunc("POST /commands/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		ran = append(ran, "stop")
		view(w, r)
	})
	mux.HandleFunc("POST /files/read", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, command.File{Path: "/f", Encoding: "utf-8", Content: "old"})
	})
	mux.HandleFunc("POST /files/write", func(w http.ResponseWriter, _ *http.Request) { answer(w, command.Written{Path: "/f"}) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &ran
}

func TestAnOldCommandServerRunsPlainCallsAndRefusesWhatItWouldIgnore(t *testing.T) {
	h, _, cs := commandHarness(t)
	old, ran := oldServer(t)
	h.service.CommandClient = func(netip.AddrPort, string) *command.Client {
		return &command.Client{HTTP: old.Client(), Base: old.URL}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"run_command", map[string]any{"workspace": "dev", "command": "x", "stdin": "y"}},
		{"run_command", map[string]any{"workspace": "dev", "command": "x", "terminal": true}},
		{"run_command", map[string]any{"workspace": "dev", "command": "x", "separateStderr": true}},
		{"run_command", map[string]any{"workspace": "dev", "command": "x", "waitFor": "y"}},
		{"get_command", map[string]any{"id": "dev.cold", "since": 0}},
		{"get_command", map[string]any{"id": "dev.cold", "since": 0, "stop": true}},
		{"get_command", map[string]any{"id": "dev.cold", "waitFor": "y"}},
		{"send_input", map[string]any{"id": "dev.cold", "input": "y"}},
		{"list_commands", map[string]any{"workspace": "dev"}},
		{"read_file", map[string]any{"workspace": "dev", "path": "f", "line": 1}},
		{"read_file", map[string]any{"workspace": "dev", "path": "f", "lines": 1}},
		{"edit_file", map[string]any{"workspace": "dev", "path": "f", "edits": []map[string]any{{"oldText": "a", "newText": "b"}}}},
	} {
		if _, msg := call(t, cs, c.tool, c.args); !strings.Contains(msg, "older than hatch's command tools") {
			t.Errorf("%s(%v) on an old server: %q", c.tool, c.args, msg)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("the old server still ran %v", *ran)
	}
	if v := mustCall(t, cs, "run_command", map[string]any{"workspace": "dev", "command": "plain", "directory": "d", "timeout": "1m", "wait": 1}); v["output"] != "ok" {
		t.Errorf("a plain run_command = %v", v)
	}
	own, err := (&command.Client{HTTP: old.Client(), Base: old.URL}).Run(context.Background(), command.RunInput{Command: "own", Internal: true})
	if err != nil || own.Output != "ok" || (*ran)[len(*ran)-1] != "own" {
		t.Errorf("hatch's own command on an old server = %+v, %v; want it to run", own, err)
	}
	if v := mustCall(t, cs, "get_command", map[string]any{"id": "dev.cold", "wait": 1}); v["state"] != "exited" {
		t.Errorf("a plain get_command = %v", v)
	}
	mustCall(t, cs, "get_command", map[string]any{"id": "dev.cold", "stop": true})
	if f := mustCall(t, cs, "read_file", map[string]any{"workspace": "dev", "path": "f", "offset": 1, "limit": 2}); f["content"] != "old" {
		t.Errorf("a plain read_file = %v", f)
	}
	mustCall(t, cs, "write_file", map[string]any{"workspace": "dev", "path": "f", "content": "x"})
}
