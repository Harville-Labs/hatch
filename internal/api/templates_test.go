package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestAWorkspaceMadeFromATemplateClonesItsRepo(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")

	saved := mustCall(t, ada, "save_template", map[string]any{
		"name": "app", "size": "large", "ttl": "8h", "remoteControl": []string{"claude"},
		"repo": "https://github.com/org/app.git", "branch": "main", "setup": "npm ci",
	})
	if ts := saved["templates"].([]any); len(ts) != 1 || ts[0].(map[string]any)["repo"] != "https://github.com/org/app.git" {
		t.Fatalf("save_template = %v", saved)
	}

	created := mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "template": "app", "ttl": "1h"})
	if created["size"] != "large" || created["repo"] != "https://github.com/org/app.git" || created["repoDir"] != "app" ||
		created["branch"] != "main" || created["setup"] != "npm ci" || created["remoteControl"].([]any)[0] != "claude" {
		t.Fatalf("create_workspace from a template = %v", created)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Spec.ShutdownTime == nil || sb.Spec.ShutdownTime.After(time.Now().Add(2*time.Hour)) {
		t.Errorf("the create's own ttl should replace the template's 8h; shutdown at %v", sb.Spec.ShutdownTime)
	}
	if got := control.SetupOf(sb); got.Repo != "https://github.com/org/app.git" || got.Command != "npm ci" {
		t.Errorf("the Sandbox's setup = %+v", got)
	}

	if _, errText := call(t, ada, "create_workspace", map[string]any{"template": "nope"}); !strings.Contains(errText, "app") {
		t.Errorf("an unknown template: %q, want an error naming the templates ada has", errText)
	}
	if _, errText := call(t, h.connect(t, "bob"), "create_workspace", map[string]any{"template": "app"}); errText == "" {
		t.Error("bob made a workspace from ada's template")
	}
}

func TestTemplatesAreListedSavedCheckedAndDeleted(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	if got := mustCall(t, ada, "list_templates", map[string]any{}); len(got["templates"].([]any)) != 0 {
		t.Fatalf("list_templates before any save = %v", got)
	}
	if _, errText := call(t, ada, "save_template", map[string]any{"name": "bad", "size": "huge"}); !strings.Contains(errText, "unknown size") {
		t.Errorf("saving an unknown size: %q", errText)
	}
	if _, errText := call(t, ada, "save_template", map[string]any{"name": "leak", "repo": "https://ghp_x@github.com/o/a"}); !strings.Contains(errText, "Account page") {
		t.Errorf("saving a token in a repo URL: %q", errText)
	}
	mustCall(t, ada, "save_template", map[string]any{"name": "web"})
	mustCall(t, ada, "save_template", map[string]any{"name": "api", "docker": true})
	listed := mustCall(t, ada, "list_templates", map[string]any{})["templates"].([]any)
	if len(listed) != 2 || listed[0].(map[string]any)["name"] != "api" || listed[0].(map[string]any)["docker"] != true {
		t.Fatalf("list_templates = %v", listed)
	}
	if got := mustCall(t, h.connect(t, "bob"), "list_templates", map[string]any{}); len(got["templates"].([]any)) != 0 {
		t.Errorf("bob sees templates %v", got)
	}
	left := mustCall(t, ada, "delete_template", map[string]any{"name": "api"})["templates"].([]any)
	if len(left) != 1 || left[0].(map[string]any)["name"] != "web" {
		t.Errorf("after delete_template: %v", left)
	}
}

func TestTheWebAppSavesATemplateAndCreatesFromIt(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	if status, body, _ := ada.do(http.MethodPut, "/api/templates/app", `{"size":"large","repo":"https://github.com/org/app.git"}`); status != http.StatusOK || !strings.Contains(body, `"name":"app"`) {
		t.Fatalf("PUT /api/templates/app = %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPut, "/api/templates/bad", `{"size":"huge"}`); status != http.StatusBadRequest || !strings.Contains(body, "unknown size") {
		t.Errorf("PUT a template with an unknown size = %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"template":"app"}`); status != http.StatusCreated || !strings.Contains(body, `"size":"large"`) || !strings.Contains(body, `"repoDir":"app"`) {
		t.Errorf("POST /api/workspaces from a template = %d %s", status, body)
	}
	if status, _, _ := ada.do(http.MethodPost, "/api/workspaces", `{"template":"nope"}`); status != http.StatusNotFound {
		t.Errorf("POST /api/workspaces from a missing template = %d, want 404", status)
	}
	if status, body, _ := ada.do(http.MethodDelete, "/api/templates/app", ""); status != http.StatusOK || !strings.Contains(body, `"templates":[]`) {
		t.Errorf("DELETE /api/templates/app = %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodGet, "/api/templates", ""); status != http.StatusOK || !strings.Contains(body, `"templates":[]`) {
		t.Errorf("GET /api/templates = %d %s", status, body)
	}
}
