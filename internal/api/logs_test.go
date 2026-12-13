package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestWebLogsAreTheOwnersOnly(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", createWeb)

	if status, body, _ := ada.do(http.MethodGet, "/api/workspaces/web/logs", ""); status != http.StatusBadRequest || !strings.Contains(body, "pod isn't running") {
		t.Errorf("logs of a workspace with no pod: %d %s; want 400 saying it isn't running", status, body)
	}
	startPod(t, h.sandbox, h.kube, "web", "10.0.0.9")

	if status, body, _ := bob.do(http.MethodGet, "/api/workspaces/web/logs", ""); status != http.StatusNotFound {
		t.Errorf("bob reads ada's logs: %d %s; want 404 as for a missing workspace", status, body)
	}
	status, body, _ := ada.do(http.MethodGet, "/api/workspaces/web/logs?lines=50", "")
	if status != http.StatusOK || !strings.Contains(body, `"container":"workspace"`) || !strings.Contains(body, `"log":"fake logs"`) {
		t.Errorf("ada's logs: %d %s; want 200 with the workspace container's log", status, body)
	}
	if status, body, _ := ada.do(http.MethodGet, "/api/workspaces/web/logs?container=hatch-login", ""); status != http.StatusBadRequest || !strings.Contains(body, control.ErrUnknownLogSource.Error()) {
		t.Errorf("a container outside the workspace's pod: %d %s; want 400", status, body)
	}
	if status, _, _ := ada.do(http.MethodGet, "/api/workspaces/web/logs?lines=many", ""); status != http.StatusBadRequest {
		t.Errorf("lines that aren't a number: %d; want 400", status)
	}
}
