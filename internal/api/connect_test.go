package api_test

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	form        = "application/x-www-form-urlencoded"
	openAPIFile = "../../docs/use/openapi.json"
	deviceGrant = "urn:ietf:params:oauth:grant-type:device_code"
)

var updateOpenAPI = flag.Bool("update-openapi", false, "write docs/use/openapi.json")

func (h *webHarness) askToConnect(t *testing.T, app, scope string) api.DeviceCode {
	t.Helper()
	status, body, _ := h.browser(t).do(http.MethodPost, "/api/v1/connect/device", url.Values{"client_id": {app}, "scope": {scope}}.Encode(), "Content-Type", form)
	var code api.DeviceCode
	if status != http.StatusOK || json.Unmarshal([]byte(body), &code) != nil {
		t.Fatalf("connect/device: %d %s", status, body)
	}
	return code
}

func (h *webHarness) pollToken(t *testing.T, app, device string) (int, string) {
	t.Helper()
	status, body, header := h.browser(t).do(http.MethodPost, "/api/v1/connect/token",
		url.Values{"grant_type": {deviceGrant}, "client_id": {app}, "device_code": {device}}.Encode(), "Content-Type", form)
	if header.Get("Cache-Control") != "no-store" {
		t.Errorf("connect/token may be cached: %v", header)
	}
	return status, body
}

func (h *webHarness) connectApp(t *testing.T, b *browser, app, scope string) string {
	t.Helper()
	code := h.askToConnect(t, app, scope)
	if status, body, _ := b.do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":true}`); status != http.StatusOK {
		t.Fatalf("approve: %d %s", status, body)
	}
	status, body := h.pollToken(t, app, code.DeviceCode)
	var token api.AppToken
	if status != http.StatusOK || json.Unmarshal([]byte(body), &token) != nil || token.Scope != scope {
		t.Fatalf("connect/token: %d %s", status, body)
	}
	return token.AccessToken
}

func signedInAs(t *testing.T, h *webHarness, subject string) *browser {
	t.Helper()
	b := h.browser(t)
	b.signIn(subject)
	return b
}

func TestAnAppGetsItsTokenOnceAfterItsUserApproves(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := signedInAs(t, h, "ada-sub")
	code := h.askToConnect(t, "Scuttle", "read workspaces")
	if code.VerificationURIComplete != h.url+"/connect?code="+code.UserCode {
		t.Errorf("verification_uri_complete = %q", code.VerificationURIComplete)
	}
	if status, body := h.pollToken(t, "Scuttle", code.DeviceCode); status != http.StatusBadRequest || !strings.Contains(body, `"authorization_pending"`) {
		t.Errorf("before approval: %d %s", status, body)
	}
	if _, body := h.pollToken(t, "Scuttle", code.DeviceCode); !strings.Contains(body, `"slow_down"`) {
		t.Errorf("asking again at once: %s", body)
	}
	if status, _, _ := h.browser(t).do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":true}`); status != http.StatusUnauthorized {
		t.Errorf("approving signed out: %d", status)
	}
	if status, _, _ := h.browser(t).do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":true}`, "Authorization", "Bearer "+makeToken(t, ada, `{"name":"bot"}`).Token); status != http.StatusForbidden {
		t.Errorf("approving with an API token: %d", status)
	}
	typed := strings.ToLower(strings.ReplaceAll(code.UserCode, "-", ""))
	if status, body, _ := ada.do(http.MethodGet, "/api/connect/"+typed, ""); status != http.StatusOK || !strings.Contains(body, `"app":"Scuttle"`) {
		t.Errorf("looking the code up as typed: %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":true}`); status != http.StatusOK {
		t.Fatalf("approve: %d %s", status, body)
	}
	if status, _, _ := signedInAs(t, h, "bob-sub").do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":true}`); status != http.StatusNotFound {
		t.Errorf("bob approving it too: %d", status)
	}
	if _, body := h.pollToken(t, "Other", code.DeviceCode); !strings.Contains(body, `"invalid_grant"`) {
		t.Errorf("another app taking the token: %s", body)
	}
	if status, body := h.pollToken(t, "Scuttle", code.DeviceCode); status != http.StatusOK || !strings.Contains(body, workspace.AppTokenPrefix) {
		t.Errorf("after approval: %d %s", status, body)
	}
	if _, body := h.pollToken(t, "Scuttle", code.DeviceCode); !strings.Contains(body, `"invalid_grant"`) {
		t.Errorf("taking the token twice: %s", body)
	}
	if strings.Contains(h.logs.String(), workspace.AppTokenPrefix) || strings.Contains(h.logs.String(), code.DeviceCode) {
		t.Error("the log holds a token or a device code")
	}
}

func TestAnAppItsUserRefusesGetsNoToken(t *testing.T) {
	h := newWebHarness(t, webSecret)
	code := h.askToConnect(t, "Scuttle", "read")
	if status, _, _ := signedInAs(t, h, "ada-sub").do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":false}`); status != http.StatusOK {
		t.Errorf("refuse: %d", status)
	}
	if _, body := h.pollToken(t, "Scuttle", code.DeviceCode); !strings.Contains(body, `"access_denied"`) {
		t.Errorf("after refusal: %s", body)
	}
}

func TestConnectRefusesUnknownScopesAndNames(t *testing.T) {
	h := newWebHarness(t, webSecret)
	for want, body := range map[string]url.Values{
		"invalid_scope":  {"client_id": {"Scuttle"}, "scope": {"admin"}},
		"invalid_client": {"client_id": {"<b>"}, "scope": {"read"}},
	} {
		if status, out, _ := h.browser(t).do(http.MethodPost, "/api/v1/connect/device", body.Encode(), "Content-Type", form); status != http.StatusBadRequest || !strings.Contains(out, want) {
			t.Errorf("%v: %d %s", body, status, out)
		}
	}
}

func TestAnAppDoesOnlyWhatItsScopesAllow(t *testing.T) {
	h := newWebHarness(t, webSecret)
	token := h.connectApp(t, signedInAs(t, h, "ada-sub"), "Scuttle", "read")
	auth := []string{"Authorization", "Bearer " + token}
	app := h.browser(t)
	hostKey := `"hostKey":"` + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(h.service.GatewayHostKey))) + `"`
	if status, body, _ := app.do(http.MethodGet, "/api/v1/account", "", auth...); status != http.StatusOK || !strings.Contains(body, `"user":"ada"`) || !strings.Contains(body, `"scopes":["read"]`) || !strings.Contains(body, hostKey) {
		t.Errorf("account: %d %s", status, body)
	}
	for _, refused := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, "/api/v1/workspaces", `{"name":"web"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/computers", `{}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/workspaces/web/tasks", `{}`, http.StatusForbidden},
		{http.MethodGet, "/api/workspaces", "", http.StatusUnauthorized},
		{http.MethodGet, "/api/env", "", http.StatusUnauthorized},
		{http.MethodGet, "/api/keys", "", http.StatusUnauthorized},
		{http.MethodPost, "/api/tokens", `{"name":"more"}`, http.StatusForbidden},
	} {
		if status, body, _ := app.do(refused.method, refused.path, refused.body, auth...); status != refused.status {
			t.Errorf("%s %s: %d %s, want %d", refused.method, refused.path, status, body, refused.status)
		}
	}
	if _, err := connectWithToken(t, h, token); err == nil {
		t.Error("an app's token opened an MCP session")
	}
}

func TestAnAppMakesAWorkspaceAndRevokingItRemovesItsKey(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := signedInAs(t, h, "ada-sub")
	auth := []string{"Authorization", "Bearer " + h.connectApp(t, ada, "Scuttle", "read workspaces ssh")}
	app := h.browser(t)
	if status, body, _ := app.do(http.MethodPost, "/api/v1/workspaces", `{"name":"web"}`, auth...); status != http.StatusCreated || !strings.Contains(body, `"name":"web"`) {
		t.Fatalf("create: %d %s", status, body)
	}
	if status, body, _ := h.browser(t).do(http.MethodGet, "/api/v1/workspaces/web", "", "Authorization", "Bearer "+h.connectApp(t, signedInAs(t, h, "bob-sub"), "Scuttle", "read")); status != http.StatusNotFound {
		t.Errorf("bob's app reading ada's workspace: %d %s", status, body)
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f app"
	in, _ := json.Marshal(api.V1Computer{Computer: "laptop", PublicKey: key, IdentityFile: "~/.ssh/hatch_scuttle"})
	status, body, _ := app.do(http.MethodPost, "/api/v1/computers", string(in), auth...)
	if status != http.StatusCreated || !strings.Contains(body, "Host web") {
		t.Fatalf("computers: %d %s", status, body)
	}
	if _, keys, _ := ada.do(http.MethodGet, "/api/keys", ""); !strings.Contains(keys, "laptop") {
		t.Fatalf("ada's keys: %s", keys)
	}
	if _, tokens, _ := ada.do(http.MethodGet, "/api/tokens", ""); !strings.Contains(tokens, `"scopes":["read","workspaces","ssh"]`) {
		t.Errorf("ada's tokens: %s", tokens)
	}
	if status, body, _ := ada.do(http.MethodDelete, "/api/tokens/Scuttle", ""); status != http.StatusOK {
		t.Fatalf("revoke: %d %s", status, body)
	}
	if _, keys, _ := ada.do(http.MethodGet, "/api/keys", ""); strings.Contains(keys, "laptop") {
		t.Errorf("the revoked app's key still logs in: %s", keys)
	}
	if status, _, _ := app.do(http.MethodGet, "/api/v1/workspaces", "", auth...); status != http.StatusUnauthorized {
		t.Errorf("the revoked app: %d", status)
	}
}

func TestAnAppDisconnectsItself(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := signedInAs(t, h, "ada-sub")
	auth := []string{"Authorization", "Bearer " + h.connectApp(t, ada, "Scuttle", "ssh")}
	other := []string{"Authorization", "Bearer " + h.connectApp(t, ada, "Scuttle", "read")}
	app := h.browser(t)
	key := `{"computer":"laptop","publicKey":"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f app"}`
	if status, body, _ := app.do(http.MethodPost, "/api/v1/computers", key, auth...); status != http.StatusCreated || strings.Contains(body, "sshConfig") {
		t.Fatalf("a key without identityFile: %d %s", status, body)
	}
	if status, body, _ := app.do(http.MethodDelete, "/api/v1/app", "", auth...); status != http.StatusOK || !strings.Contains(body, `"disconnected":"Scuttle"`) {
		t.Fatalf("disconnect: %d %s", status, body)
	}
	if status, _, _ := app.do(http.MethodDelete, "/api/v1/app", "", auth...); status != http.StatusUnauthorized {
		t.Errorf("disconnecting twice: %d", status)
	}
	if _, keys, _ := ada.do(http.MethodGet, "/api/keys", ""); strings.Contains(keys, "laptop") {
		t.Errorf("the disconnected app's key still logs in: %s", keys)
	}
	if status, _, _ := app.do(http.MethodGet, "/api/v1/account", "", other...); status != http.StatusOK {
		t.Errorf("another app of ada's: %d", status)
	}
	if status, body, _ := ada.do(http.MethodDelete, "/api/v1/app", ""); status != http.StatusBadRequest {
		t.Errorf("ada disconnecting without an app: %d %s", status, body)
	}
}

func TestAnAppIsToldWhenWaitingIsNoUse(t *testing.T) {
	h := newWebHarness(t, webSecret)
	auth := []string{"Authorization", "Bearer " + h.connectApp(t, signedInAs(t, h, "ada-sub"), "Scuttle", "read workspaces")}
	app := h.browser(t)
	app.do(http.MethodPost, "/api/v1/workspaces", `{"name":"web"}`, auth...)
	if status, body, _ := app.do(http.MethodGet, "/api/v1/workspaces/web/wait?timeout=1s", "", auth...); status != http.StatusOK || strings.Contains(body, `"blocked"`) || !strings.Contains(body, `"next":"it is starting"`) {
		t.Errorf("a starting workspace: %d %s", status, body)
	}
	if status, body, _ := app.do(http.MethodPost, "/api/v1/workspaces/web/sleep", "", auth...); status != http.StatusOK {
		t.Fatalf("sleep: %d %s", status, body)
	}
	if status, body, _ := app.do(http.MethodGet, "/api/v1/workspaces/web/wait?timeout=1s", "", auth...); status != http.StatusOK || !strings.Contains(body, `"blocked":true`) || strings.Contains(body, "wake_workspace") {
		t.Errorf("a sleeping workspace: %d %s", status, body)
	}
}

func TestAnAppReadsWhatRemoteControlWaitsFor(t *testing.T) {
	h := newWebHarness(t, webSecret)
	auth := []string{"Authorization", "Bearer " + h.connectApp(t, signedInAs(t, h, "ada-sub"), "Scuttle", "read workspaces")}
	app := h.browser(t)
	app.do(http.MethodPost, "/api/v1/workspaces", `{"name":"rc","remoteControl":["codex"]}`, auth...)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	for state, want := range map[string]string{"installing": `"next":"its Remote Control is still installing`, "connected": `"next":"it is ready`} {
		serveRemoteControl(t, h, "rc", state)
		if status, body, _ := app.do(http.MethodGet, "/api/v1/workspaces/rc/wait?timeout=1s", "", auth...); status != http.StatusOK || strings.Contains(body, `"blocked"`) || !strings.Contains(body, want) {
			t.Errorf("while %s: %d %s", state, status, body)
		}
	}
}

func TestSleepingForgetsAFailedClone(t *testing.T) {
	h := newWebHarness(t, webSecret)
	auth := []string{"Authorization", "Bearer " + h.connectApp(t, signedInAs(t, h, "ada-sub"), "Scuttle", "read workspaces")}
	app := h.browser(t)
	app.do(http.MethodPost, "/api/v1/workspaces", `{"name":"app","repo":"https://github.com/org/app.git"}`, auth...)
	wait := func() string {
		_, body, _ := app.do(http.MethodGet, "/api/v1/workspaces/app/wait?timeout=1s", "", auth...)
		return body
	}
	sandboxes := h.sandbox.AgentsV1beta1().Sandboxes(namespace)
	patch := `{"metadata":{"annotations":{"` + idle.SetupStatusAnnotation + `":"clone-failed"}}}`
	if _, err := sandboxes.Patch(context.Background(), "app", types.MergePatchType, []byte(patch), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	if body := wait(); !strings.Contains(body, `"next":"it is starting"`) {
		t.Errorf("starting again after a failed clone: %s", body)
	}
	markReady(t, h.sandbox, "app")
	if body := wait(); !strings.Contains(body, `"blocked":true`) || !strings.Contains(body, "Account page") {
		t.Errorf("after a failed clone: %s", body)
	}
	for _, step := range []string{"sleep", "wake"} {
		if status, body, _ := app.do(http.MethodPost, "/api/v1/workspaces/app/"+step, "", auth...); status != http.StatusOK {
			t.Fatalf("%s: %d %s", step, status, body)
		}
	}
	if body := wait(); strings.Contains(body, `"blocked"`) {
		t.Errorf("woken to clone again: %s", body)
	}
}

func TestAnAppDisconnectingTwiceAtOnceIsToldItIsGone(t *testing.T) {
	h := newWebHarness(t, webSecret)
	auth := []string{"Authorization", "Bearer " + h.connectApp(t, signedInAs(t, h, "ada-sub"), "Scuttle", "read")}
	statuses := make(chan int)
	for range 4 {
		app := h.browser(t)
		go func() {
			status, _, _ := app.do(http.MethodDelete, "/api/v1/app", "", auth...)
			statuses <- status
		}()
	}
	got := map[int]int{}
	for range 4 {
		got[<-statuses]++
	}
	if got[http.StatusOK] != 1 || got[http.StatusUnauthorized] != 3 {
		t.Errorf("4 disconnects at once: %v, want one 200 and three 401", got)
	}
}

func TestAnAppRequestExpires(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := signedInAs(t, h, "ada-sub")
	code := h.askToConnect(t, "Scuttle", "read")
	now := h.service.Now()
	h.service.Now = func() time.Time { return now.Add(11 * time.Minute) }
	if status, _, _ := ada.do(http.MethodPost, "/api/connect/"+code.UserCode, `{"approve":true}`); status != http.StatusNotFound {
		t.Errorf("approving an expired request: %d", status)
	}
	if _, body := h.pollToken(t, "Scuttle", code.DeviceCode); !strings.Contains(body, `"expired_token"`) {
		t.Errorf("polling an expired request: %s", body)
	}
}

func TestSignInReturnsToTheConnectPageOnly(t *testing.T) {
	h := newWebHarness(t, webSecret)
	for to, want := range map[string]string{
		"/connect?code=BCDF-GHJK": "/connect?code=BCDF-GHJK",
		"//evil.example.com":      "/",
		"/connect?code=x&next=//": "/",
	} {
		b := h.browser(t)
		authorize := b.redirect(b.base + "/auth/login?return=" + url.QueryEscape(to))
		if got := b.redirect(b.redirect(authorize + "&subject=ada-sub")); got != want {
			t.Errorf("return %q went to %q, want %q", to, got, want)
		}
	}
}

func TestTheOpenAPIDocumentIsCurrent(t *testing.T) {
	h := newWebHarness(t, webSecret)
	status, served, _ := h.browser(t).do(http.MethodGet, "/api/v1/openapi.json", "")
	if status != http.StatusOK {
		t.Fatalf("openapi.json: %d %s", status, served)
	}
	if *updateOpenAPI {
		if err := os.WriteFile(openAPIFile, []byte(served), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(openAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != served {
		t.Error("docs/use/openapi.json is out of date: run scripts/generate.sh. Within v1, only add routes, optional inputs and answer fields")
	}
}

type slowBody struct {
	first, rest io.Reader
	started     chan struct{}
	release     chan struct{}
}

func (b *slowBody) Read(p []byte) (int, error) {
	if n, err := b.first.Read(p); err == nil {
		return n, nil
	}
	if b.started != nil {
		close(b.started)
		b.started = nil
		<-b.release
	}
	return b.rest.Read(p)
}

func TestAnAppDisconnectedDuringARequestAddsNoKey(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := signedInAs(t, h, "ada-sub")
	token := h.connectApp(t, ada, "Scuttle", "ssh")
	started, release := make(chan struct{}), make(chan struct{})
	body := &slowBody{first: strings.NewReader("{"), started: started, release: release,
		rest: strings.NewReader(`"computer":"laptop","publicKey":"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f app","identityFile":"~/.ssh/a"}`)}
	req, err := http.NewRequest(http.MethodPost, h.url+"/api/v1/computers", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	answered := make(chan int)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			answered <- 0
			return
		}
		resp.Body.Close()
		answered <- resp.StatusCode
	}()
	<-started
	if status, out, _ := ada.do(http.MethodDelete, "/api/tokens/Scuttle", ""); status != http.StatusOK {
		t.Fatalf("disconnect: %d %s", status, out)
	}
	close(release)
	if status := <-answered; status != http.StatusUnauthorized {
		t.Errorf("the request that outlived the app: %d", status)
	}
	if _, keys, _ := ada.do(http.MethodGet, "/api/keys", ""); strings.Contains(keys, "laptop") {
		t.Errorf("a disconnected app added a key: %s", keys)
	}
}
