package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func operatorHarness(t *testing.T) (h *webHarness, ada, bob *browser) {
	t.Helper()
	h = newWebHarness(t, webSecret)
	h.service.Config.Operators = []string{"bob"}
	ada, bob = h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"name":"web","image":"ghcr.io/harville-labs/hatch/workspace:latest","remoteControl":["codex"]}`); status != http.StatusCreated {
		t.Fatalf("ada's create: %d %s", status, body)
	}
	return h, ada, bob
}

func TestAnOperatorsWakeMustFitTheOwnersQuota(t *testing.T) {
	h, ada, bob := operatorHarness(t)
	bob.do(http.MethodPost, "/api/admin/workspaces/web/sleep", "")
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"name":"big","size":"large"}`); status != http.StatusCreated {
		t.Fatalf("ada's create: %d %s", status, body)
	}
	if status, body, _ := bob.do(http.MethodPost, "/api/admin/workspaces/web/wake", ""); status != http.StatusBadRequest || !strings.Contains(body, "over quota") {
		t.Errorf("bob wakes ada past her quota: %d %s; want 400 over quota", status, body)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil || sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeSuspended {
		t.Errorf("web is %v, %v; want it left asleep", sb.Spec.OperatingMode, err)
	}
}

func TestOnlyAnOperatorSeesEveryWorkspaceAndUser(t *testing.T) {
	_, ada, bob := operatorHarness(t)

	for _, req := range [][2]string{
		{http.MethodGet, "/api/admin/workspaces"},
		{http.MethodGet, "/api/admin/users"},
		{http.MethodPost, "/api/admin/workspaces/web/sleep"},
		{http.MethodPost, "/api/admin/workspaces/web/wake"},
		{http.MethodDelete, "/api/admin/workspaces/web?confirm=web"},
	} {
		status, body, _ := ada.do(req[0], req[1], "")
		if status != http.StatusForbidden || !strings.Contains(body, "api.operators") || strings.Contains(body, `"owner"`) {
			t.Errorf("ada %s %s: %d %s; want 403 naming api.operators and nothing else", req[0], req[1], status, body)
		}
	}

	status, body, _ := bob.do(http.MethodGet, "/api/admin/workspaces", "")
	var workspaces struct{ Workspaces []control.FleetWorkspace }
	if err := json.Unmarshal([]byte(body), &workspaces); status != http.StatusOK || err != nil {
		t.Fatalf("bob's workspace list: %d %s %v", status, body, err)
	}
	if len(workspaces.Workspaces) != 1 || workspaces.Workspaces[0].Name != "web" || workspaces.Workspaces[0].Owner != "ada" || len(workspaces.Workspaces[0].RemoteControl) != 1 {
		t.Errorf("bob sees %+v; want ada's workspace web with its Remote Control", workspaces.Workspaces)
	}

	status, body, _ = bob.do(http.MethodGet, "/api/admin/users", "")
	var users struct{ Users []control.FleetUser }
	if err := json.Unmarshal([]byte(body), &users); status != http.StatusOK || err != nil {
		t.Fatalf("bob's user list: %d %s %v", status, body, err)
	}
	if len(users.Users) != 3 || users.Users[0].Name != "ada" || users.Users[0].Quota.Used.Workspaces != 1 || users.Users[0].Keys != 1 || !users.Users[0].Web || users.Users[2].Web {
		t.Errorf("bob sees users %+v; want ada using 1 workspace with 1 key and web sign-in, bob, and carol without", users.Users)
	}

	for who, b := range map[string]*browser{"ada": ada, "bob": bob} {
		_, body, _ := b.do(http.MethodGet, "/api/session", "")
		if want := `"operator":` + map[string]string{"ada": "false", "bob": "true"}[who]; !strings.Contains(body, want) {
			t.Errorf("%s's session = %s; want %s", who, body, want)
		}
	}
}

func TestTheOperatorViewNeverReturnsASecret(t *testing.T) {
	h, _, bob := operatorHarness(t)
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{
		"the sign-in token":  control.SignInToken(sb),
		"the MCP key":        sb.Annotations[workspace.MCPKeyAnnotation],
		"ada's SSH key":      "ssh-ed25519 AAAA",
		"ada's OIDC subject": "ada-sub",
		"the issuer":         h.issuer.URL,
		"an SSH command":     `"ssh"`,
		"an ssh config":      "sshConfig",
	}
	for _, path := range []string{"/api/admin/workspaces", "/api/admin/users"} {
		_, body, _ := bob.do(http.MethodGet, path, "")
		for what, secret := range secrets {
			if secret == "" {
				t.Fatalf("the test found no %s to look for", what)
			}
			if strings.Contains(body, secret) {
				t.Errorf("GET %s returns %s: %s", path, what, body)
			}
		}
	}
}

func TestAnOperatorSleepsWakesAndDeletesAnotherUsersWorkspaceAndEachActionIsAudited(t *testing.T) {
	h, ada, bob := operatorHarness(t)
	mode := func() agentsv1beta1.SandboxOperatingMode {
		sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "web", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return sb.Spec.OperatingMode
	}

	if status, body, _ := bob.do(http.MethodPost, "/api/admin/workspaces/web/sleep", ""); status != http.StatusOK || mode() != agentsv1beta1.SandboxOperatingModeSuspended || !strings.Contains(body, `"owner":"ada"`) {
		t.Fatalf("bob sleeps ada's web: %d %s, mode %s; want 200 and suspended", status, body, mode())
	}
	if status, body, _ := bob.do(http.MethodPost, "/api/admin/workspaces/web/wake", ""); status != http.StatusOK || mode() != agentsv1beta1.SandboxOperatingModeRunning {
		t.Fatalf("bob wakes ada's web: %d %s, mode %s; want 200 and running", status, body, mode())
	}
	if status, body, _ := bob.do(http.MethodPost, "/api/admin/workspaces/nope/sleep", ""); status != http.StatusNotFound {
		t.Errorf("bob sleeps a missing workspace: %d %s; want 404", status, body)
	}
	if status, body, _ := bob.do(http.MethodDelete, "/api/admin/workspaces/web?confirm=other", ""); status != http.StatusBadRequest {
		t.Errorf("bob's delete with the wrong name confirmed: %d %s; want 400", status, body)
	}
	if status, body, _ := bob.do(http.MethodDelete, "/api/admin/workspaces/web?confirm=web", ""); status != http.StatusOK {
		t.Fatalf("bob deletes ada's web: %d %s", status, body)
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces", ""); body != "{\"workspaces\":[]}\n" {
		t.Errorf("ada's list after bob's delete: %s", body)
	}

	logs := h.logs.String()
	for _, want := range []string{
		"msg=\"operator action\" audit=true operator=bob action=sleep workspace=web owner=ada result=done",
		"msg=\"operator action\" audit=true operator=bob action=wake workspace=web owner=ada result=done",
		"msg=\"operator action\" audit=true operator=bob action=delete workspace=web owner=ada result=refused",
		"msg=\"operator action\" audit=true operator=bob action=delete workspace=web owner=ada result=done",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("the log lacks %q:\n%s", want, logs)
		}
	}
}

func TestARefusedOperatorActionIsAuditedAndChangesNothing(t *testing.T) {
	h, ada, _ := operatorHarness(t)
	ada.do(http.MethodPost, "/api/admin/workspaces/web/sleep", "")
	if want := `msg="operator action" audit=true operator=ada action=sleep workspace=web owner="" result=refused`; !strings.Contains(h.logs.String(), want) {
		t.Errorf("the log lacks %q:\n%s", want, h.logs.String())
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces/web", ""); strings.Contains(body, `"state":"suspended"`) {
		t.Errorf("a refused sleep suspended the workspace: %s", body)
	}
}
