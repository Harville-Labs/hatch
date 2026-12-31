package api_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const image = "ghcr.io/harville-labs/hatch/workspace:latest"

func TestOnlyTheGatewayKeyMayConnect(t *testing.T) {
	h := newHarness(t)
	if _, err := h.dial(t, "ada", newSigner(t)); err == nil {
		t.Fatal("a key other than the gateway's upstream key connected")
	}
	if _, err := h.dial(t, "Not-A-Label", h.gateway); err == nil {
		t.Fatal("a username that is no DNS label connected")
	}
}

func TestACommandIsRefused(t *testing.T) {
	h := newHarness(t)
	client, err := h.dial(t, "ada", h.gateway)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out, err := session.CombinedOutput("rm -rf /")
	if err == nil {
		t.Fatalf("exec succeeded: %s", out)
	}
}

func TestToolsCarryAnnotations(t *testing.T) {
	cs := setupHarness(t).connect(t, "ada")
	mustCall(t, cs, "get_setup", nil)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	type hints struct{ readOnly, destructive bool }
	want := map[string]hints{
		"list_workspaces":         {readOnly: true},
		"get_workspace":           {readOnly: true},
		"get_quota":               {readOnly: true},
		"git_logins":              {readOnly: true},
		"create_workspace":        {},
		"list_templates":          {readOnly: true},
		"save_template":           {},
		"delete_template":         {destructive: true},
		"wait_workspace":          {readOnly: true},
		"connect_computer":        {},
		"disconnect_computer":     {destructive: true},
		"request_workspace":       {},
		"update_workspace":        {destructive: true},
		"sleep_workspace":         {},
		"wake_workspace":          {},
		"reconnect_workspace":     {destructive: true},
		"delete_workspace":        {destructive: true},
		"build_image":             {},
		"build_status":            {readOnly: true},
		"screenshot_workspace":    {readOnly: true},
		"run_command":             {destructive: true},
		"get_command":             {},
		"read_file":               {readOnly: true},
		"write_file":              {destructive: true},
		"edit_file":               {destructive: true},
		"send_input":              {destructive: true},
		"list_commands":           {readOnly: true},
		"start_task":              {},
		"spawn_agent":             {},
		"move_session":            {},
		"collect_agent":           {destructive: true},
		"get_task":                {readOnly: true},
		"list_tasks":              {readOnly: true},
		"send_task_message":       {},
		"cancel_task":             {destructive: true},
		"get_setup":               {readOnly: true},
		"list_model_servers":      {readOnly: true},
		"add_model_server":        {},
		"check_model_server":      {},
		"set_model_server_models": {},
		"remove_model_server":     {destructive: true},
		"list_credentials":        {readOnly: true},
		"set_credential":          {},
		"delete_credential":       {destructive: true},
	}
	for _, tool := range res.Tools {
		w, ok := want[tool.Name]
		if !ok {
			t.Errorf("unexpected tool %s", tool.Name)
			continue
		}
		delete(want, tool.Name)
		a := tool.Annotations
		destructive := a.DestructiveHint == nil || *a.DestructiveHint
		if a == nil || a.ReadOnlyHint != w.readOnly || (!w.readOnly && destructive != w.destructive) {
			t.Errorf("%s annotations = %+v, want readOnly %v destructive %v", tool.Name, a, w.readOnly, w.destructive)
		}
	}
	for name := range want {
		t.Errorf("missing tool %s", name)
	}
}

func TestAccountToolsAppearOnceASessionNeedsThem(t *testing.T) {
	listed := func(cs *mcp.ClientSession) bool {
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == "set_credential" })
	}
	h := setupHarness(t)
	for _, tool := range []string{"get_setup", "list_credentials"} {
		ada := h.connect(t, "ada")
		if listed(ada) {
			t.Fatal("a new session lists the account tools")
		}
		mustCall(t, ada, tool, nil)
		if !listed(ada) {
			t.Errorf("calling %s didn't add the account tools", tool)
		}
	}
	if listed(h.connect(t, "ada")) {
		t.Error("one session's account tools show in another")
	}
}

func TestCreateWithWaitAnswersOnceTheWorkspaceIsReady(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	go func() {
		for {
			if _, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{}); err == nil {
				markReady(t, h.sandbox, "dev")
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	got := mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "wait": true})
	if got["ready"] != true || got["state"] != "running" || !strings.Contains(got["next"].(string), "ssh") {
		t.Fatalf("create_workspace with wait = %v, want it ready", got)
	}
	if got := mustCall(t, ada, "wake_workspace", map[string]any{"name": "dev", "wait": true}); got["ready"] != true {
		t.Fatalf("wake_workspace with wait = %v, want it ready", got)
	}
}

func TestIdleTimeoutIsSetChangedAndRemovedWithoutARestart(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	if got := mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "idleTimeout": "30m"}); got["idleTimeout"] != "30m" {
		t.Fatalf("create_workspace = %v, want its idleTimeout", got)
	}
	for _, step := range []struct{ set, want string }{{"never", "never"}, {"", "never"}, {"default", ""}} {
		got := mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "idleTimeout": step.set})
		sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if shown, _ := got["idleTimeout"].(string); shown != step.want || sb.Annotations["hatch.harville.dev/idle-timeout"] != step.want || got["change"] != nil {
			t.Errorf("idleTimeout %q left %q (change %v), want %q and no restart", step.set, shown, got["change"], step.want)
		}
	}
	for _, bad := range []string{"soon", "-5m", "10s"} {
		if _, errText := call(t, ada, "update_workspace", map[string]any{"name": "dev", "idleTimeout": bad}); !strings.Contains(errText, "idleTimeout must be") {
			t.Errorf("idleTimeout %q: %q", bad, errText)
		}
	}
}

func TestCreateAndUpdateDescribeEverySize(t *testing.T) {
	res, err := newHarness(t).connect(t, "ada").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	described := map[string]string{}
	for _, tool := range res.Tools {
		described[tool.Name] = tool.Description
	}
	for _, name := range []string{"create_workspace", "update_workspace"} {
		for _, want := range []string{"small requests 500m CPU and 2Gi memory, limited to 1 CPU and 2Gi memory", "large requests 4 CPU and 8Gi memory, limited to 4 CPU and 8Gi memory", "The default is small."} {
			if !strings.Contains(described[name], want) {
				t.Errorf("%s description %q lacks %q", name, described[name], want)
			}
		}
	}
}

func TestCreateListGetAndDelete(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")

	created := mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "ttl": "2h"})
	if created["name"] != "dev" || created["size"] != "small" || !strings.Contains(created["sshConfig"].(string), "IdentitiesOnly yes") {
		t.Fatalf("create_workspace = %v", created)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Labels["hatch.harville.dev/owner"] != "ada" || sb.Spec.ShutdownTime == nil {
		t.Fatalf("created Sandbox labels %v lifecycle %+v", sb.Labels, sb.Spec.Lifecycle)
	}

	list := mustCall(t, ada, "list_workspaces", nil)
	if ws := list["workspaces"].([]any); len(ws) != 1 || ws[0].(map[string]any)["name"] != "dev" {
		t.Fatalf("list_workspaces = %v", list)
	}
	got := mustCall(t, ada, "get_workspace", map[string]any{"name": "dev"})
	requests, limits := got["requests"].(map[string]any), got["limits"].(map[string]any)
	if got["image"] != image || requests["cpu"] != "500m" || requests["memory"] != "2Gi" || limits["cpu"] != "1" || limits["memory"] != "2Gi" || got["disk"] != "10Gi" {
		t.Fatalf("get_workspace = %v, want small's requests, limits and the default disk", got)
	}

	if _, errText := call(t, ada, "delete_workspace", map[string]any{"name": "dev"}); !strings.Contains(errText, "confirm must equal") {
		t.Fatalf("delete without confirm: %q", errText)
	}
	if _, errText := call(t, ada, "delete_workspace", map[string]any{"name": "dev", "confirm": "yes"}); !strings.Contains(errText, "confirm must equal") {
		t.Fatalf("delete with a wrong confirm: %q", errText)
	}
	mustCall(t, ada, "delete_workspace", map[string]any{"name": "dev", "confirm": "dev"})
	if list := mustCall(t, ada, "list_workspaces", nil); len(list["workspaces"].([]any)) != 0 {
		t.Fatalf("list after delete = %v", list)
	}
}

func TestCreateRefusesWhatTheCallerMayNotHave(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	tests := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"name": "big", "image": image, "size": "large", "disk": "1Gi"}, ""},
		{map[string]any{"name": "more", "image": image, "disk": "1Gi"}, "cpu would total 5, above the quota of 4"},
		{map[string]any{"name": "evil", "image": "docker.io/evil:latest"}, "not in the chart's images.allowed list"},
		{map[string]any{"name": "hatch", "image": image}, "reserved"},
		{map[string]any{"name": "big", "image": image, "size": "small"}, "name is taken"},
	}
	for _, tt := range tests {
		_, errText := call(t, ada, "create_workspace", tt.args)
		if tt.want == "" && errText != "" || tt.want != "" && !strings.Contains(errText, tt.want) {
			t.Errorf("create_workspace(%v) error %q, want %q", tt.args, errText, tt.want)
		}
	}
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "big"})
	mustCall(t, ada, "update_workspace", map[string]any{"name": "big", "size": "small"})
	mustCall(t, ada, "create_workspace", map[string]any{"name": "second", "image": image, "disk": "1Gi"})
	if _, errText := call(t, ada, "create_workspace", map[string]any{"name": "third", "image": image, "disk": "1Gi"}); !strings.Contains(errText, "3 workspaces would exceed the quota of 2") {
		t.Errorf("a third workspace: %q", errText)
	}
	mustCall(t, ada, "wake_workspace", map[string]any{"name": "big"})
	if _, errText := call(t, ada, "update_workspace", map[string]any{"name": "second", "size": "large"}); !strings.Contains(errText, "over quota") {
		t.Errorf("growing past the cpu quota: %q", errText)
	}
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "second"})
	mustCall(t, ada, "update_workspace", map[string]any{"name": "second", "size": "large"})
	if _, errText := call(t, ada, "wake_workspace", map[string]any{"name": "second"}); !strings.Contains(errText, "workspace second can't wake") || !strings.Contains(errText, "cpu would total 5") {
		t.Errorf("waking past the cpu quota: %q", errText)
	}
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "big"})
	mustCall(t, ada, "wake_workspace", map[string]any{"name": "second"})
}

func TestGetQuotaReportsWhatAdmitCounts(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "big", "image": image, "size": "large", "disk": "1Gi"})
	mustCall(t, h.connect(t, "bob"), "create_workspace", map[string]any{"name": "bobs", "image": image})
	got := mustCall(t, ada, "get_quota", nil)
	quota, used := got["quota"].(map[string]any), got["used"].(map[string]any)
	if quota["workspaces"] != 2.0 || quota["cpu"] != "4" {
		t.Errorf("get_quota quota = %v, want ada's User's quota of 2 workspaces and 4 CPU", quota)
	}
	if used["workspaces"] != 1.0 || used["cpu"] != "4" || used["memory"] != "8Gi" || used["storage"] != "1Gi" {
		t.Errorf("get_quota used = %v, want ada's large workspace only", used)
	}
	if _, errText := call(t, ada, "create_workspace", map[string]any{"name": "more", "image": image, "disk": "1Gi"}); !strings.Contains(errText, "cpu would total 5, above the quota of 4") {
		t.Errorf("the next create: %q, want the cpu get_quota reported to refuse it", errText)
	}
}

func TestAnotherUsersWorkspaceIsInvisible(t *testing.T) {
	h := newHarness(t)
	mustCall(t, h.connect(t, "bob"), "create_workspace", map[string]any{"name": "bobs", "image": image})
	ada := h.connect(t, "ada")

	if list := mustCall(t, ada, "list_workspaces", nil); len(list["workspaces"].([]any)) != 0 {
		t.Fatalf("ada lists bob's workspace: %v", list)
	}
	for _, tool := range []string{"get_workspace", "sleep_workspace", "wake_workspace", "update_workspace", "screenshot_workspace"} {
		if _, errText := call(t, ada, tool, map[string]any{"name": "bobs"}); !strings.Contains(errText, "no workspace with that name") {
			t.Errorf("%s on bob's workspace: %q, want not found", tool, errText)
		}
	}
	if _, errText := call(t, ada, "delete_workspace", map[string]any{"name": "bobs", "confirm": "bobs"}); !strings.Contains(errText, "no workspace with that name") {
		t.Errorf("delete_workspace on bob's workspace: %q", errText)
	}
	if _, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "bobs", metav1.GetOptions{}); err != nil {
		t.Fatalf("bob's workspace is gone: %v", err)
	}
}

func TestSleepAndWakeSetTheOperatingMode(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image})
	if got := mustCall(t, ada, "sleep_workspace", map[string]any{"name": "dev"}); got["state"] != "suspended" {
		t.Fatalf("sleep_workspace = %v", got)
	}
	mode := func() agentsv1beta1.SandboxOperatingMode {
		sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return sb.Spec.OperatingMode
	}
	if mode() != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Fatal("sleep_workspace left the Sandbox running")
	}
	if got := mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "image": "ghcr.io/harville-labs/hatch/workspace:next"}); got["image"] != "ghcr.io/harville-labs/hatch/workspace:next" {
		t.Fatalf("update_workspace = %v", got)
	}
	if got := mustCall(t, ada, "wake_workspace", map[string]any{"name": "dev"}); got["state"] != "starting" {
		t.Fatalf("wake_workspace = %v", got)
	}
	if mode() != agentsv1beta1.SandboxOperatingModeRunning {
		t.Fatal("wake_workspace left the Sandbox suspended")
	}
}

func TestUpdateRestartsARunningWorkspaceOnceItsPodStops(t *testing.T) {
	tests := []struct {
		name   string
		update map[string]any
		want   func(map[string]any) bool
	}{
		{"a new image", map[string]any{"image": "ghcr.io/harville-labs/hatch/workspace:next"},
			func(got map[string]any) bool { return got["image"] == "ghcr.io/harville-labs/hatch/workspace:next" }},
		{"new Remote Control harnesses", map[string]any{"remoteControl": []string{"claude"}},
			func(got map[string]any) bool { return reflect.DeepEqual(got["remoteControl"], []any{"claude"}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			ada := h.connect(t, "ada")
			mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image})
			sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
			stopped := make(chan agentsv1beta1.SandboxOperatingMode, 1)
			go func() {
				for {
					sb, err := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
					if err == nil && sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
						sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionSuspended), Status: metav1.ConditionTrue, Reason: "PodTerminated"}}
						_, _ = sandboxes.UpdateStatus(context.Background(), sb, metav1.UpdateOptions{})
						stopped <- sb.Spec.OperatingMode
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
			}()
			tt.update["name"] = "dev"
			got := mustCall(t, ada, "update_workspace", tt.update)
			if <-stopped != agentsv1beta1.SandboxOperatingModeSuspended {
				t.Fatal("the update never suspended the workspace")
			}
			sb, err := sandboxes.Get(context.Background(), "dev", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !tt.want(got) || sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning {
				t.Fatalf("after update: %v, mode %s; want the change, running again", got, sb.Spec.OperatingMode)
			}
		})
	}
}

func TestRemoteControlIsSetShownAndTurnedOffThroughTheTools(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	created := mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image, "remoteControl": []string{"codex", "claude"}})
	if got := created["remoteControl"]; !reflect.DeepEqual(got, []any{"claude", "codex"}) {
		t.Fatalf("create_workspace remoteControl = %v, want [claude codex]", got)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := sb.Annotations[workspace.RemoteControlAnnotation]; got != "claude,codex" {
		t.Fatalf("annotation = %q, want claude,codex", got)
	}
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "dev"})
	if got := mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "ttl": "1h"}); !reflect.DeepEqual(got["remoteControl"], []any{"claude", "codex"}) {
		t.Fatalf("an update without remoteControl changed it: %v", got["remoteControl"])
	}
	if got := mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "remoteControl": []string{}}); got["remoteControl"] != nil {
		t.Fatalf("update_workspace with an empty remoteControl = %v, want it off", got["remoteControl"])
	}
	if got := mustCall(t, ada, "get_workspace", map[string]any{"name": "dev"}); got["remoteControl"] != nil {
		t.Fatalf("get_workspace remoteControl = %v after turning it off", got["remoteControl"])
	}
}
