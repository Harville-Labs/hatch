package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// keyWithASlash returns an authorized_keys line whose fingerprint holds a
// '/', so its DELETE path needs escaping.
func keyWithASlash(t *testing.T) (line, fingerprint string) {
	t.Helper()
	for range 200 {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		key, err := ssh.NewPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		if fp := ssh.FingerprintSHA256(key); strings.Contains(fp, "/") {
			return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), fp
		}
	}
	t.Fatal("no fingerprint with a '/' in 200 keys")
	return "", ""
}

func keyJSON(line string) string {
	body, _ := json.Marshal(map[string]string{"key": line})
	return string(body)
}

func TestAUserAddsAndRemovesOnlyTheirOwnKeys(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	line, fp := keyWithASlash(t)

	status, body, _ := ada.do(http.MethodPost, "/api/keys", keyJSON(line+" laptop"))
	if status != http.StatusCreated || !strings.Contains(body, `"fingerprint":"`+fp+`"`) || !strings.Contains(body, `"comment":"laptop"`) {
		t.Fatalf("ada adds a key: %d %s", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/keys", keyJSON(line)); status != http.StatusBadRequest || !strings.Contains(body, "already have") {
		t.Errorf("ada adds the same key again: %d %s; want 400", status, body)
	}
	if _, body, _ := bob.do(http.MethodGet, "/api/keys", ""); strings.Contains(body, fp) {
		t.Errorf("bob's keys list ada's: %s", body)
	}
	path := "/api/keys/" + url.PathEscape(fp)
	if status, body, _ := bob.do(http.MethodDelete, path, ""); status != http.StatusNotFound {
		t.Errorf("bob removes ada's key: %d %s; want 404", status, body)
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/keys", ""); !strings.Contains(body, fp) {
		t.Fatalf("ada's key is gone after bob tried to remove it: %s", body)
	}
	status, body, _ = ada.do(http.MethodDelete, path, "")
	if status != http.StatusOK || strings.Contains(body, fp) || !strings.Contains(body, `"line":"ssh-ed25519 AAAA"`) {
		t.Errorf("ada removes her key: %d %s; want 200 with only her first key left", status, body)
	}
}

func TestAKeyWithOptionsIsRefused(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	line, fp := keyWithASlash(t)
	for name, body := range map[string]string{
		"options":   keyJSON(`command="/bin/sh" ` + line),
		"two lines": keyJSON(line + "\n" + line),
		"not a key": keyJSON("hello"),
		"no key":    `{"line":"` + line + `"}`,
	} {
		if status, answer, _ := ada.do(http.MethodPost, "/api/keys", body); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s; want 400", name, status, answer)
		}
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/keys", ""); strings.Contains(body, fp) {
		t.Errorf("a refused key was saved: %s", body)
	}
}

func TestEnvValuesAreNeverReturnedByAnyRoute(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	const value = "ghp-a-secret-value-0123456789"

	var answers []string
	check := func(method, path, body string, want int) string {
		t.Helper()
		status, answer, _ := ada.do(method, path, body)
		if status != want {
			t.Errorf("%s %s: %d %s; want %d", method, path, status, answer, want)
		}
		answers = append(answers, method+" "+path+": "+answer)
		return answer
	}
	if got := check(http.MethodPut, "/api/env/GH_TOKEN", `{"value":"`+value+`"}`, http.StatusOK); got != "{\"names\":[\"GH_TOKEN\"]}\n" {
		t.Errorf("PUT /api/env/GH_TOKEN = %s; want only its name", got)
	}
	check(http.MethodPut, "/api/env/ANTHROPIC_API_KEY", `{"value":"sk-other"}`, http.StatusOK)
	if got := check(http.MethodGet, "/api/env", "", http.StatusOK); got != "{\"names\":[\"ANTHROPIC_API_KEY\",\"GH_TOKEN\"]}\n" {
		t.Errorf("GET /api/env = %s; want both names, sorted", got)
	}
	check(http.MethodGet, "/api/session", "", http.StatusOK)
	check(http.MethodGet, "/api/keys", "", http.StatusOK)
	check(http.MethodGet, "/api/workspaces", "", http.StatusOK)
	check(http.MethodPost, "/api/workspaces", createWeb, http.StatusCreated)
	check(http.MethodGet, "/api/workspaces/web", "", http.StatusOK)
	for _, answer := range answers {
		if strings.Contains(answer, value) || strings.Contains(answer, "sk-other") {
			t.Errorf("a route returned a value: %s", answer)
		}
	}

	secret, err := h.kube.CoreV1().Secrets(namespace).Get(context.Background(), "hatch-env-ada", metav1.GetOptions{})
	if err != nil || string(secret.Data["GH_TOKEN"]) != value {
		t.Fatalf("hatch-env-ada = %v, %v; want GH_TOKEN saved", secret, err)
	}
	if got := check(http.MethodDelete, "/api/env/GH_TOKEN", "", http.StatusOK); got != "{\"names\":[\"ANTHROPIC_API_KEY\"]}\n" {
		t.Errorf("DELETE /api/env/GH_TOKEN = %s", got)
	}
}

func TestAnEnvNameHatchReservesIsRefused(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	for _, name := range []string{"PATH", "DOCKER_HOST", "SSH_AUTH_SOCK", "HATCH_X", "MY-KEY"} {
		if status, body, _ := ada.do(http.MethodPut, "/api/env/"+name, `{"value":"x"}`); status != http.StatusBadRequest {
			t.Errorf("PUT /api/env/%s: %d %s; want 400", name, status, body)
		}
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/env", ""); body != "{\"names\":[]}\n" {
		t.Errorf("a refused name was saved: %s", body)
	}
}

func TestABearerTokenFromMCPsAudienceDrivesTheWorkspaces(t *testing.T) {
	h := newWebHarness(t, webSecret)
	token, err := h.issuer.Mint("ada-sub", audience, h.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	script := h.browser(t)
	auth := []string{"Authorization", "Bearer " + token}
	if status, body, _ := script.do(http.MethodPost, "/api/workspaces", createWeb, auth...); status != http.StatusCreated {
		t.Fatalf("POST /api/workspaces with ada's bearer token: %d %s", status, body)
	}
	if status, body, _ := script.do(http.MethodGet, "/api/workspaces", "", auth...); status != http.StatusOK || !strings.Contains(body, `"name":"web"`) {
		t.Errorf("GET /api/workspaces with ada's bearer token: %d %s; want her new workspace", status, body)
	}
	if status, body, _ := script.do(http.MethodPut, "/api/env/GH_TOKEN", `{"value":"x"}`, auth...); status != http.StatusOK {
		t.Errorf("PUT /api/env/GH_TOKEN with ada's bearer token: %d %s", status, body)
	}
	if script.cookie("hatch_session") != "" {
		t.Error("a bearer request was given a session cookie")
	}
	bob := h.browser(t)
	bob.signIn("bob-sub")
	if _, body, _ := bob.do(http.MethodGet, "/api/workspaces", ""); strings.Contains(body, `"web"`) {
		t.Errorf("bob sees the workspace ada's token made: %s", body)
	}
}

func TestABearerTokenForAnUnmappedIdentityGets401(t *testing.T) {
	h := newWebHarness(t, webSecret)
	mint := func(subject, aud string) string {
		token, err := h.issuer.Mint(subject, aud, h.clock.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	ada := h.browser(t)
	ada.signIn("ada-sub")
	for name, header := range map[string]string{
		"an identity no User maps":     "Bearer " + mint("eve-sub", audience),
		"a User without spec.oidc":     "Bearer " + mint("carol", audience),
		"a token for another audience": "Bearer " + mint("ada-sub", "someone-else"),
		"not a token":                  "Bearer nonsense",
		"another scheme":               "Basic YWRhOnB3",
	} {
		if status, body, _ := ada.do(http.MethodGet, "/api/workspaces", "", "Authorization", header); status != http.StatusUnauthorized {
			t.Errorf("%s, sent with ada's session cookie: %d %s; want 401", name, status, body)
		}
	}
}
