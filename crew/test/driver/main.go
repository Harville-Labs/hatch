// Command driver runs crew's MCP task tools end to end, as test/standalone.sh starts it: over stdio through `docker`, or over streamable HTTP with a bearer token.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func call(cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		panic(err)
	}
	if res.IsError {
		panic(fmt.Sprintf("%s: %v", name, res.Content[0].(*mcp.TextContent).Text))
	}
	data, _ := json.Marshal(res.StructuredContent)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return out
}

func must(ok bool, format string, a ...any) {
	if !ok {
		fmt.Printf("FAIL: "+format+"\n", a...)
		os.Exit(1)
	}
}

func main() {
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "standalone-test"}, nil)
	var t mcp.Transport
	switch os.Args[1] {
	case "stdio":
		t = &mcp.CommandTransport{Command: exec.Command("docker", os.Args[2:]...)}
	case "http":
		t = &mcp.StreamableClientTransport{Endpoint: os.Args[2], HTTPClient: &http.Client{Transport: bearer{os.Args[3]}}}
		if len(os.Args) > 4 {
			_, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: os.Args[2], HTTPClient: &http.Client{Transport: bearer{"wrong"}}}, nil)
			must(err != nil, "a wrong token connected")
			fmt.Println("wrong token refused:", strings.SplitN(err.Error(), "\n", 2)[0])
		}
	}
	cs, err := client.Connect(ctx, t, nil)
	if err != nil {
		panic(err)
	}
	defer cs.Close()
	for _, h := range []string{"claude", "codex", "opencode"} {
		v := call(cs, "start_task", map[string]any{"harness": h, "prompt": "fix the bug"})
		id := v["id"].(string)
		v = call(cs, "get_task", map[string]any{"id": id, "wait": 30})
		fmt.Printf("%s %s: %s answer=%q pullRequests=%v progress=%v\n", h, id, v["state"], v["answer"], v["pullRequests"], v["progress"])
		must(v["state"] == "succeeded" && strings.Contains(v["answer"].(string), "fix the bug"), "%s first turn: %v", h, v)
		call(cs, "send_task_message", map[string]any{"id": id, "prompt": "add a test"})
		v = call(cs, "get_task", map[string]any{"id": id, "wait": 30})
		fmt.Printf("%s follow-up: %s turns=%v answer=%q\n", h, v["state"], v["turns"], v["answer"])
		must(v["state"] == "succeeded" && v["turns"] == 2.0 && strings.Contains(v["answer"].(string), "add a test"), "%s follow-up: %v", h, v)
	}
	v := call(cs, "start_task", map[string]any{"harness": "claude", "prompt": "sleep"})
	time.Sleep(2 * time.Second)
	v = call(cs, "cancel_task", map[string]any{"id": v["id"]})
	fmt.Println("cancel:", v["state"])
	must(v["state"] == "cancelled", "cancel: %v", v)
	l := call(cs, "list_tasks", map[string]any{})
	fmt.Println("list_tasks:", len(l["tasks"].([]any)), "tasks")
	must(len(l["tasks"].([]any)) == 4, "list: %v", l)
	fmt.Println("PASS")
}
