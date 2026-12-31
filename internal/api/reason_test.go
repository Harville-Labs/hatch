package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/login"
)

func TestAFailedHarnesssReasonReachesOnlyItsOwner(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","remoteControl":["claude","codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	setReady(t, h, "rc", metav1.ConditionTrue, "Ready")
	answerFrom(t, h, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(login.WorkspaceStatus{Harnesses: []login.HarnessStatus{
			{Harness: "claude", SignedIn: login.Yes, RemoteControl: "failed", RemoteControlMessage: "Error: connect ECONNREFUSED 127.0.0.1:9"},
			{Harness: "codex", SignedIn: login.Yes, RemoteControl: "failed", RemoteControlMessage: "Pairing code: SMOKE-1234"},
		}})
	}))

	const shown = `"remoteControlMessage":"Error: connect ECONNREFUSED 127.0.0.1:9"`
	status, body, _ := ada.do(http.MethodGet, "/api/workspaces/rc/sign-ins", "")
	if status != http.StatusOK || !strings.Contains(body, shown) || strings.Contains(body, "SMOKE") {
		t.Errorf("sign-ins answered %d %s; want claude's reason and no code", status, body)
	}
	if status, body, _ := bob.do(http.MethodGet, "/api/workspaces/rc/sign-ins", ""); status != http.StatusNotFound || strings.Contains(body, "ECONNREFUSED") {
		t.Errorf("bob reading ada's sign-ins: %d %s, want 404", status, body)
	}
	got, err := h.service.Wait(context.Background(), "ada", api.WaitInput{Name: "rc", Timeout: "5s"})
	if err != nil || len(got.RemoteControl) != 2 || got.RemoteControl[0].RemoteControlMessage != "Error: connect ECONNREFUSED 127.0.0.1:9" || got.RemoteControl[1].RemoteControlMessage != "" {
		t.Errorf("wait = %+v, %v; want claude's reason and no code", got, err)
	}
	if strings.Contains(got.Next, "ECONNREFUSED") {
		t.Errorf("next holds the harness's own text, which CI logs print: %s", got.Next)
	}
}
