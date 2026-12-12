package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/telemetry/telemetrytest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func toolCalls(t *testing.T, g prometheus.Gatherer, tool, result string) float64 {
	t.Helper()
	return telemetrytest.Value(t, g, "hatch_api_tool_calls_total", map[string]string{"tool": tool, "result": result})
}

func TestToolCallsAreCountedByToolAndResult(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")

	mustCall(t, ada, "list_workspaces", nil)
	_, _ = call(t, ada, "get_workspace", map[string]any{"name": "missing"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = ada.CallTool(ctx, &mcp.CallToolParams{Name: "steal_keys"})

	if got := toolCalls(t, h.metrics, "list_workspaces", "ok"); got != 1 {
		t.Errorf("list_workspaces ok = %v, want 1", got)
	}
	if got := toolCalls(t, h.metrics, "get_workspace", "error"); got != 1 {
		t.Errorf("get_workspace error = %v, want 1", got)
	}
	if got := toolCalls(t, h.metrics, "unknown", "error"); got != 1 {
		t.Errorf("unknown tool errors = %v, want 1: a name the server lacks must not become a label", got)
	}
}

func TestHTTPCountsRefusedTokensByReason(t *testing.T) {
	h := newHTTPHarness(t)
	for _, token := range []string{
		h.token(t, "eve-sub"),
		"not-a-token",
	} {
		req, _ := http.NewRequest(http.MethodPost, h.url+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	for reason, want := range map[string]float64{"unmapped": 1, "invalid": 1, "error": 0} {
		got := telemetrytest.Value(t, h.metrics, "hatch_api_http_token_refusals_total", map[string]string{"reason": reason})
		if got != want {
			t.Errorf("%s refusals = %v, want %v", reason, got, want)
		}
	}
}

func TestInventoryReportsEveryUsersWorkspacesQuotaAndBuilds(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "web", "image": "ghcr.io/harville-labs/hatch/workspace:latest", "size": "small"})
	failed := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "b1", Labels: map[string]string{workspace.BuildLabel: "true", workspace.OwnerLabel: "bob"}},
		Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}}}
	if _, err := h.kube.BatchV1().Jobs(namespace).Create(context.Background(), failed, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(api.Inventory{Service: h.service, Log: slog.New(slog.DiscardHandler)})

	for _, c := range []struct {
		name   string
		labels map[string]string
		want   float64
	}{
		{"hatch_inventory_up", map[string]string{}, 1},
		{"hatch_workspace_info", map[string]string{"workspace": "web", "owner": "ada", "state": "starting", "size": "small"}, 1},
		{"hatch_quota_limit", map[string]string{"owner": "ada", "resource": "workspaces"}, 2},
		{"hatch_quota_used", map[string]string{"owner": "ada", "resource": "workspaces"}, 1},
		{"hatch_quota_used", map[string]string{"owner": "ada", "resource": "cpu"}, 1},
		{"hatch_quota_used", map[string]string{"owner": "bob", "resource": "workspaces"}, 0},
		{"hatch_quota_limit", map[string]string{"owner": "bob", "resource": "cpu"}, 8},
		{"hatch_quota_limit", map[string]string{"owner": "bob", "resource": "gpu"}, 1},
		{"hatch_quota_used", map[string]string{"owner": "ada", "resource": "gpu"}, 0},
		{"hatch_builds", map[string]string{"owner": "bob", "state": "failed"}, 1},
	} {
		if got := telemetrytest.Value(t, reg, c.name, c.labels); got != c.want {
			t.Errorf("%s%v = %v, want %v", c.name, c.labels, got, c.want)
		}
	}
}
