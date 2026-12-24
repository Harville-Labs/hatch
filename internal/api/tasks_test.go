package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/crew/taskhttp"
	"github.com/Harville-Labs/hatch/crew/tools"
	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
)

type taskServer struct {
	mu      sync.Mutex
	reached []string
	started []task.StartInput
	tasks   map[string]task.View
}

func (f *taskServer) Start(_ context.Context, in task.StartInput) (task.View, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, in)
	v := task.View{ID: "tabcdefghijkl", Harness: in.Harness, State: task.Running, Created: time.Now()}
	f.tasks[v.ID] = v
	return v, nil
}

func (f *taskServer) Get(_ context.Context, in task.GetInput) (task.View, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.tasks[in.ID]
	if !ok {
		return task.View{}, task.ErrNotFound
	}
	v.State, v.Answer = task.Succeeded, "opened https://github.com/o/r/pull/1"
	return v, nil
}

func (f *taskServer) List(context.Context, task.ListInput) (task.List, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := task.List{Tasks: []task.Summary{}}
	for _, v := range f.tasks {
		out.Tasks = append(out.Tasks, task.Summarize(v))
	}
	return out, nil
}

func (f *taskServer) Send(_ context.Context, in task.SendInput) (task.View, error) {
	return task.View{ID: in.ID, State: task.Queued, Turns: 2}, nil
}

func (f *taskServer) Cancel(_ context.Context, in task.IDInput) (task.View, error) {
	return task.View{ID: in.ID, State: task.Cancelled}, nil
}

func serveTasks(t *testing.T, h *webHarness) *taskServer {
	t.Helper()
	f := &taskServer{tasks: map[string]task.View{}}
	srv := httptest.NewServer(taskhttp.Handler(f))
	t.Cleanup(srv.Close)
	inner := api.HTTPTasks(5 * time.Second)
	target := netip.MustParseAddrPort(srv.Listener.Addr().String())
	h.service.TaskClient = func(addr netip.AddrPort, token string) tools.Backend {
		f.mu.Lock()
		f.reached = append(f.reached, addr.String()+" "+token)
		f.mu.Unlock()
		return inner(target, token)
	}
	return f
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func connectWithToken(t *testing.T, h *webHarness, token string) (*mcp.ClientSession, error) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "orchestrator"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: h.url + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{token}}, DisableStandaloneSSE: true,
	}, nil)
	if err == nil {
		t.Cleanup(func() { _ = cs.Close() })
	}
	return cs, err
}

func makeToken(t *testing.T, b *browser, body string) api.CreatedToken {
	t.Helper()
	status, out, header := b.do(http.MethodPost, "/api/tokens", body)
	var created api.CreatedToken
	if status != http.StatusCreated || json.Unmarshal([]byte(out), &created) != nil || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("POST /api/tokens: %d %s", status, out)
	}
	return created
}

func TestAnAPITokenActsAsItsUserOnMCPAndTheAPIUntilRevoked(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	created := makeToken(t, ada, `{"name":"grok-bot"}`)
	if !strings.HasPrefix(created.Token, "hatch_") || created.ExpiresAt.Sub(created.CreatedAt) != 30*24*time.Hour {
		t.Fatalf("created %+v", created)
	}
	_, list, _ := ada.do(http.MethodGet, "/api/tokens", "")
	if !strings.Contains(list, "grok-bot") || strings.Contains(list, created.Token) {
		t.Errorf("GET /api/tokens = %s", list)
	}
	users, _ := h.service.Fleet.Users(context.Background())
	for _, u := range users {
		if u.Name == "ada" && (len(u.Spec.APITokens) != 1 || u.Spec.APITokens[0].Hash == created.Token || len(u.Spec.APITokens[0].Hash) != 64) {
			t.Errorf("ada's stored tokens = %+v", u.Spec.APITokens)
		}
	}

	bot := h.browser(t)
	if status, body, _ := bot.do(http.MethodGet, "/api/workspaces", "", "Authorization", "Bearer "+created.Token); status != http.StatusOK {
		t.Errorf("the token on the web API: %d %s", status, body)
	}
	if status, body, _ := bot.do(http.MethodPost, "/api/tokens", `{"name":"successor"}`, "Authorization", "Bearer "+created.Token); status != http.StatusForbidden {
		t.Errorf("a token made a token: %d %s", status, body)
	}
	cs, err := connectWithToken(t, h, created.Token)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_quota", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Fatalf("get_quota with the token: %v %+v", err, res)
	}
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "save_template", Arguments: map[string]any{"name": "bot", "size": "small"}}); err != nil || res.IsError {
		t.Fatalf("save_template with the token: %v %+v", err, res)
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/templates", ""); !strings.Contains(body, `"bot"`) {
		t.Errorf("the token's template isn't ada's: %s", body)
	}
	if strings.Contains(h.logs.String(), created.Token) {
		t.Error("the token reached the log")
	}

	if status, body, _ := ada.do(http.MethodDelete, "/api/tokens/grok-bot", ""); status != http.StatusOK {
		t.Fatalf("revoke: %d %s", status, body)
	}
	if status, _, _ := bot.do(http.MethodGet, "/api/workspaces", "", "Authorization", "Bearer "+created.Token); status != http.StatusUnauthorized {
		t.Errorf("a revoked token on the web API: %d", status)
	}
	if _, err := connectWithToken(t, h, created.Token); err == nil {
		t.Error("a revoked token connected to /mcp")
	}
}

func TestAnExpiredOrUnknownAPITokenIsRefused(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	created := makeToken(t, ada, `{"name":"short","expiresIn":"1h"}`)
	for _, body := range []string{`{"name":"x","expiresIn":"9000h"}`, `{"name":"-bad"}`, `{"name":"short"}`} {
		if status, out, _ := ada.do(http.MethodPost, "/api/tokens", body); status != http.StatusBadRequest {
			t.Errorf("POST /api/tokens %s: %d %s", body, status, out)
		}
	}
	h.service.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	bot := h.browser(t)
	for _, token := range []string{created.Token, "hatch_AAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if status, _, _ := bot.do(http.MethodGet, "/api/workspaces", "", "Authorization", "Bearer "+token); status != http.StatusUnauthorized {
			t.Errorf("token %q: %d, want 401", token[:10], status)
		}
	}
}

func TestTaskToolsRunInTheCallersWorkspaceThroughItsTaskServer(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	f := serveTasks(t, h)
	adaToken := makeToken(t, ada, `{"name":"bot"}`).Token
	bobToken := makeToken(t, bob, `{"name":"bot"}`).Token
	cs, err := connectWithToken(t, h, adaToken)
	if err != nil {
		t.Fatal(err)
	}

	if _, msg := call(t, cs, "start_task", map[string]any{"harness": "claude", "prompt": "fix it"}); !strings.Contains(msg, "workspace is required") {
		t.Errorf("start_task without a workspace: %q", msg)
	}
	v, msg := call(t, cs, "start_task", map[string]any{"workspace": "dev", "harness": "claude", "prompt": "fix it", "repo": "https://github.com/o/r"})
	if msg != "" || v["id"] != "dev.tabcdefghijkl" || v["workspace"] != "dev" {
		t.Fatalf("start_task = %v %q", v, msg)
	}
	if f.started[0].Workspace != "" || f.started[0].Repo != "https://github.com/o/r" {
		t.Errorf("the task server got %+v", f.started[0])
	}
	v, _ = call(t, cs, "get_task", map[string]any{"id": "dev.tabcdefghijkl", "wait": 1})
	if v["state"] != "succeeded" || v["id"] != "dev.tabcdefghijkl" {
		t.Errorf("get_task = %v", v)
	}
	l, _ := call(t, cs, "list_tasks", map[string]any{})
	if tasks := l["tasks"].([]any); len(tasks) != 1 || tasks[0].(map[string]any)["id"] != "dev.tabcdefghijkl" {
		t.Errorf("list_tasks = %v", l)
	}
	if v, _ = call(t, cs, "cancel_task", map[string]any{"id": "dev.tabcdefghijkl"}); v["state"] != "cancelled" {
		t.Errorf("cancel_task = %v", v)
	}
	status, body, _ := ada.do(http.MethodGet, "/api/workspaces/dev/tasks", "")
	if status != http.StatusOK || !strings.Contains(body, "dev.tabcdefghijkl") {
		t.Errorf("GET /api/workspaces/dev/tasks: %d %s", status, body)
	}

	sb, _ := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	for _, r := range f.reached {
		if r != "10.0.0.9:8224 "+control.SignInToken(sb) {
			t.Errorf("the API reached %q, want the pod's 8224 with the Sandbox's token", r)
		}
	}

	bobs, err := connectWithToken(t, h, bobToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, msg := call(t, bobs, "get_task", map[string]any{"id": "dev.tabcdefghijkl"}); !strings.Contains(msg, "no workspace with that name") {
		t.Errorf("bob read ada's task: %q", msg)
	}
	if status, _, _ := bob.do(http.MethodGet, "/api/workspaces/dev/tasks", ""); status != http.StatusNotFound {
		t.Errorf("bob listed ada's tasks: %d", status)
	}
}

func TestStartTaskWakesASleepingWorkspaceAndCanCreateOne(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	serveTasks(t, h)
	sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
	sb, _ := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
	sb.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	sb.Spec.PodTemplate.Spec.Containers[0].Env = nil
	if _, err := sandboxes.Update(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, msg := call(t, cs, "get_task", map[string]any{"id": "dev.tabcdefghijkl"}); !strings.Contains(msg, "asleep") {
		t.Errorf("get_task in a sleeping workspace: %q", msg)
	}
	if _, msg := call(t, cs, "start_task", map[string]any{"workspace": "dev", "harness": "codex", "prompt": "go"}); msg != "" {
		t.Fatalf("start_task in a sleeping workspace: %q", msg)
	}
	woke, _ := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
	if woke.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning || control.SignInToken(woke) == "" {
		t.Errorf("after start_task the workspace is %s with token %q", woke.Spec.OperatingMode, control.SignInToken(woke))
	}

	if _, msg := call(t, cs, "start_task", map[string]any{"workspace": "fresh", "harness": "opencode", "prompt": "go"}); !strings.Contains(msg, "no workspace with that name") {
		t.Errorf("start_task in a missing workspace without createIfMissing: %q", msg)
	}
	h.service.TaskStartWait = time.Second
	_, _ = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "start_task", Arguments: map[string]any{"workspace": "fresh", "harness": "opencode", "prompt": "go", "createIfMissing": true}})
	fresh, err := sandboxes.Get(context.Background(), "fresh", metav1.GetOptions{})
	if err != nil || strings.Join(control.RemoteControlOf(fresh), ",") != "opencode" || control.SignInToken(fresh) == "" {
		t.Errorf("createIfMissing made %v, %v", fresh, err)
	}
}

func TestTheInstallScriptIsServedPinnedToThisHatchWithoutSignIn(t *testing.T) {
	h := newWebHarness(t, webSecret)
	anyone := h.browser(t)
	for _, path := range []string{"/install", "/grok"} {
		status, body, header := anyone.do(http.MethodGet, path, "")
		if status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/plain") ||
			!strings.Contains(body, "version='test'") || !strings.Contains(body, "hatch='"+h.url+"'") {
			t.Errorf("GET %s: %d %s %.200s", path, status, header.Get("Content-Type"), body)
		}
	}
}

func TestStartTaskSaysAWorkspaceOnAnOlderImageHasNoTaskServer(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"old","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "old", "10.0.0.9")
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	inner := api.HTTPTasks(5 * time.Second)
	h.service.TaskClient = func(_ netip.AddrPort, token string) tools.Backend {
		return inner(netip.MustParseAddrPort(srv.Listener.Addr().String()), token)
	}
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Now()
	if _, msg := call(t, cs, "start_task", map[string]any{"workspace": "old", "harness": "claude", "prompt": "go"}); !strings.Contains(msg, "no task server") || time.Since(begun) > 5*time.Second {
		t.Errorf("start_task on an old task server: %q after %s", msg, time.Since(begun))
	}
}

func TestStartTaskPollsNoFasterOnceTheWorkspaceRuns(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"dev","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	startPod(t, h.sandbox, h.kube, "dev", "10.0.0.9")
	h.service.TaskStartWait = 3 * time.Second
	var tries atomic.Int32
	closed := api.HTTPTasks(time.Second)
	h.service.TaskClient = func(_ netip.AddrPort, token string) tools.Backend {
		if tries.Add(1) == 1 {
			markReady(t, h.sandbox, "dev")
		}
		return closed(netip.MustParseAddrPort("127.0.0.1:1"), token)
	}
	cs, err := connectWithToken(t, h, makeToken(t, ada, `{"name":"bot"}`).Token)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	_, _ = cs.CallTool(ctx, &mcp.CallToolParams{Name: "start_task", Arguments: map[string]any{"workspace": "dev", "harness": "claude", "prompt": "hi"}})
	if n := tries.Load(); n < 2 || n > 5 {
		t.Errorf("start_task tried the task server %d times in 2.5s, want about one a second", n)
	}
}
