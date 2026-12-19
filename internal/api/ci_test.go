package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/oidctest"
)

// mainJob is what GitHub Actions puts in the identity token of a job on
// acme/app's main branch.
func mainJob() map[string]any {
	return map[string]any{
		"repository": "acme/app", "repository_owner": "acme", "ref": "refs/heads/main",
		"run_id": "4242", "run_attempt": "1", "actor": "someone",
	}
}

func (h *webHarness) ciToken(t *testing.T, issuer *oidctest.Issuer, aud string, ttl time.Duration, claims map[string]any) []string {
	t.Helper()
	token, err := issuer.MintClaims("repo:acme/app:ref:refs/heads/main", aud, h.clock.Now().Add(ttl), claims)
	if err != nil {
		t.Fatal(err)
	}
	return []string{"Authorization", "Bearer " + token}
}

func TestACIJobsTokenDrivesItsUsersWorkspaces(t *testing.T) {
	h := newWebHarness(t, webSecret)
	job := h.browser(t)
	auth := h.ciToken(t, h.ciIssuer, h.url, 10*time.Minute, mainJob())

	if status, body, _ := job.do(http.MethodPost, "/api/workspaces", createWeb, auth...); status != http.StatusCreated {
		t.Fatalf("POST /api/workspaces with the job's token: %d %s", status, body)
	}
	ada := h.browser(t)
	ada.signIn("ada-sub")
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces", ""); !strings.Contains(body, `"name":"web"`) {
		t.Errorf("ada doesn't see the workspace the job made for her: %s", body)
	}
	if status, body, _ := job.do(http.MethodGet, "/api/workspaces/web/wait?timeout=1ms", "", auth...); status != http.StatusOK || !strings.Contains(body, `"next":"still not ready`) {
		t.Errorf("GET /api/workspaces/web/wait: %d %s; want the starting workspace", status, body)
	}
	if status, body, _ := job.do(http.MethodGet, "/api/workspaces/web/wait?timeout=1h", "", auth...); status != http.StatusBadRequest {
		t.Errorf("a wait past 15m: %d %s; want 400", status, body)
	}
	if status, body, _ := job.do(http.MethodDelete, "/api/workspaces/web?confirm=web", "", auth...); status != http.StatusOK {
		t.Fatalf("DELETE /api/workspaces/web with the job's token: %d %s", status, body)
	}

	log := h.logs.String()
	for _, want := range []string{`msg="CI request"`, "user=ada", "method=POST", "path=/api/workspaces", "repository=acme/app", "ref=refs/heads/main", "run_id=4242", "method=DELETE"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log misses %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "someone") || strings.Contains(log, auth[1][len("Bearer "):]) {
		t.Errorf("the log holds the actor or the token:\n%s", log)
	}
}

func TestCITokensNoRuleMatchesGet401(t *testing.T) {
	h := newWebHarness(t, webSecret)
	forger, err := oidctest.New(h.ciIssuer.URL)
	if err != nil {
		t.Fatal(err)
	}
	with := func(change func(map[string]any)) map[string]any {
		claims := mainJob()
		change(claims)
		return claims
	}
	for name, auth := range map[string][]string{
		"another repository":           h.ciToken(t, h.ciIssuer, h.url, time.Hour, with(func(c map[string]any) { c["repository"] = "evil/app" })),
		"another ref":                  h.ciToken(t, h.ciIssuer, h.url, time.Hour, with(func(c map[string]any) { c["ref"] = "refs/heads/feature" })),
		"no ref":                       h.ciToken(t, h.ciIssuer, h.url, time.Hour, with(func(c map[string]any) { delete(c, "ref") })),
		"another audience":             h.ciToken(t, h.ciIssuer, "https://other.example.com", time.Hour, mainJob()),
		"an expired token":             h.ciToken(t, h.ciIssuer, h.url, -time.Minute, mainJob()),
		"a key the issuer didn't sign": h.ciToken(t, forger, h.url, time.Hour, mainJob()),
	} {
		if status, body, _ := h.browser(t).do(http.MethodPost, "/api/workspaces", createWeb, auth...); status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s; want 401", name, status, body)
		}
	}
	if _, body, _ := h.browser(t).do(http.MethodGet, "/api/workspaces", "", h.ciToken(t, h.ciIssuer, h.url, time.Hour, mainJob())...); strings.Contains(body, `"web"`) {
		t.Errorf("a refused token made a workspace: %s", body)
	}
}

func TestACIJobsTokenCantChangeKeysCredentialsTemplatesOrOtherUsers(t *testing.T) {
	h := newWebHarness(t, webSecret)
	h.service.Config.Operators = []string{"ada"}
	auth := h.ciToken(t, h.ciIssuer, h.url, time.Hour, mainJob())
	for _, req := range [][3]string{
		{http.MethodGet, "/api/keys", ""},
		{http.MethodPost, "/api/keys", `{"key":"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ8cSlmUXr8U8w2QfFpfzMMBRWuBDvSpnu6VqbrHXHdm job"}`},
		{http.MethodPut, "/api/env/GH_TOKEN", `{"value":"x"}`},
		{http.MethodGet, "/api/logins", ""},
		{http.MethodGet, "/api/session", ""},
		{http.MethodGet, "/api/admin/workspaces", ""},
		{http.MethodDelete, "/api/admin/workspaces/web?confirm=web", ""},
		{http.MethodPost, "/api/workspaces/web/sign-ins/claude", ""},
		{http.MethodGet, "/api/templates", ""},
		{http.MethodPut, "/api/templates/web", `{"image":"ghcr.io/x/y:1"}`},
		{http.MethodDelete, "/api/templates/web", ""},
	} {
		if status, body, _ := h.browser(t).do(req[0], req[1], req[2], auth...); status != http.StatusForbidden || !strings.Contains(body, "a CI job's token may only") {
			t.Errorf("%s %s with the job's token: %d %s; want 403", req[0], req[1], status, body)
		}
	}
	if log := h.logs.String(); !strings.Contains(log, `msg="refused a CI request"`) || !strings.Contains(log, "path=/api/keys") {
		t.Errorf("refused CI requests aren't logged:\n%s", log)
	}
}

func TestTheMCPEndpointRefusesACIJobsToken(t *testing.T) {
	h := newWebHarness(t, webSecret)
	auth := h.ciToken(t, h.ciIssuer, h.url, time.Hour, mainJob())
	status, body, _ := h.browser(t).do(http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		append(auth, "Accept", "application/json, text/event-stream")...)
	if status != http.StatusUnauthorized {
		t.Errorf("POST /mcp with the job's token: %d %s; want 401", status, body)
	}
	for _, tool := range []string{"get_setup", "set_credential", "add_model_server"} {
		status, body, _ := h.browser(t).do(http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+tool+`","arguments":{}}}`,
			append(auth, "Accept", "application/json, text/event-stream")...)
		if status != http.StatusUnauthorized {
			t.Errorf("%s with the job's token: %d %s; want 401", tool, status, body)
		}
	}
}
