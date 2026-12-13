package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/control"
)

const createWeb = `{"name":"web","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`

func TestWebSignInActsAsTheUserTheIdentityMapsTo(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	if to := ada.signIn("ada-sub"); to != "/" {
		t.Fatalf("sign-in sent the browser to %q; want /", to)
	}
	status, body, _ := ada.do(http.MethodGet, "/api/session", "")
	if status != http.StatusOK {
		t.Fatalf("GET /api/session: %d %s", status, body)
	}
	var session struct {
		User    string              `json:"user"`
		Quota   control.QuotaReport `json:"quota"`
		Options control.FormOptions `json:"options"`
		MCPURL  string              `json:"mcpUrl"`
	}
	if err := json.Unmarshal([]byte(body), &session); err != nil {
		t.Fatal(err)
	}
	if session.User != "ada" || session.Quota.Quota.Workspaces != 2 || session.Options.DefaultSize != "small" || len(session.Options.Sizes) != 3 {
		t.Errorf("session = %s; want ada with her quota of 2 workspaces and the three sizes", body)
	}
	if session.MCPURL != h.url+"/mcp" {
		t.Errorf("session mcpUrl = %q; want the MCP endpoint %s/mcp", session.MCPURL, h.url)
	}
}

func TestWebRefusesASignInNoSingleUserMaps(t *testing.T) {
	h := newWebHarness(t, webSecret)
	for _, subject := range []string{"eve-sub", "carol"} {
		b := h.browser(t)
		if to := b.signIn(subject); to != "/?signin=unmapped" {
			t.Errorf("%s: sign-in sent the browser to %q; want /?signin=unmapped", subject, to)
		}
		if status, body, _ := b.do(http.MethodGet, "/api/session", ""); status != http.StatusUnauthorized {
			t.Errorf("%s: GET /api/session after a refused sign-in: %d %s; want 401", subject, status, body)
		}
	}
}

func TestWebRefusesACallbackFromAnotherSignIn(t *testing.T) {
	h := newWebHarness(t, webSecret)
	b := h.browser(t)
	authorize := b.redirect(h.url + "/auth/login")
	callback := b.redirect(authorize + "&subject=ada-sub")
	forged := strings.Replace(callback, "state=", "state=x", 1)
	if to := b.redirect(forged); to != "/?signin=failed" {
		t.Errorf("a callback with another state sent the browser to %q; want /?signin=failed", to)
	}
	stranger := h.browser(t)
	if to := stranger.redirect(callback); to != "/?signin=failed" {
		t.Errorf("a callback without the browser's login cookie sent it to %q; want /?signin=failed", to)
	}
}

func TestWebRefusesATamperedOrForeignCookie(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	good := ada.cookie("hatch_session")
	flipped := []byte(good)
	flipped[len(flipped)/2] ^= 1

	other := newWebHarness(t, strings.ToUpper(webSecret))
	foreign := other.browser(t)
	foreign.signIn("ada-sub")

	loginOnly := h.browser(t)
	resp, err := loginOnly.client.Get(h.url + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var loginValue string
	for _, c := range resp.Cookies() {
		if c.Name == "hatch_login" {
			loginValue = c.Value
		}
	}

	for name, value := range map[string]string{
		"garbage":                         "not-a-sealed-value",
		"a flipped byte":                  string(flipped),
		"a cookie sealed by another API":  foreign.cookie("hatch_session"),
		"the login cookie as the session": loginValue,
	} {
		b := h.browser(t)
		b.setCookie("hatch_session", value)
		if status, body, _ := b.do(http.MethodGet, "/api/workspaces", ""); status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s; want 401", name, status, body)
		}
	}
}

func TestWebActsOnlyOnTheCallersWorkspaces(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", createWeb); status != http.StatusCreated || !strings.Contains(body, `"name":"web"`) {
		t.Fatalf("ada's create: %d %s", status, body)
	}

	if _, body, _ := bob.do(http.MethodGet, "/api/workspaces", ""); strings.Contains(body, `"web"`) {
		t.Errorf("bob lists ada's workspace: %s", body)
	}
	for _, req := range [][2]string{
		{http.MethodGet, "/api/workspaces/web"},
		{http.MethodPost, "/api/workspaces/web/sleep"},
		{http.MethodPost, "/api/workspaces/web/wake"},
		{http.MethodDelete, "/api/workspaces/web?confirm=web"},
	} {
		if status, body, _ := bob.do(req[0], req[1], ""); status != http.StatusNotFound || !strings.Contains(body, "no workspace with that name") {
			t.Errorf("bob %s %s: %d %s; want 404 as for a missing workspace", req[0], req[1], status, body)
		}
	}

	steps := []struct{ method, path, want string }{
		{http.MethodGet, "/api/workspaces/web", `"sshConfig":"Host web`},
		{http.MethodPost, "/api/workspaces/web/sleep", `"state":"suspended"`},
		{http.MethodPost, "/api/workspaces/web/wake", `"state":"starting"`},
		{http.MethodDelete, "/api/workspaces/web?confirm=web", `{"deleted":"web"}`},
	}
	for _, s := range steps {
		if status, body, _ := ada.do(s.method, s.path, ""); status != http.StatusOK || !strings.Contains(body, s.want) {
			t.Errorf("ada %s %s: %d %s; want 200 with %s", s.method, s.path, status, body, s.want)
		}
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces", ""); body != "{\"workspaces\":[]}\n" {
		t.Errorf("ada's list after the delete: %s", body)
	}
}

func TestWebUpdatesOnlyTheCallersWorkspaceNamedInThePath(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")
	ada.do(http.MethodPost, "/api/workspaces", createWeb)
	if status, body, _ := bob.do(http.MethodPatch, "/api/workspaces/web", `{"ttl":"8h"}`); status != http.StatusNotFound {
		t.Errorf("bob's update of ada's workspace: %d %s; want 404", status, body)
	}
	status, body, _ := ada.do(http.MethodPatch, "/api/workspaces/web", `{"name":"other","ttl":"8h"}`)
	if status != http.StatusOK || !strings.Contains(body, `"name":"web"`) || !strings.Contains(body, `"expiresAt"`) {
		t.Errorf("ada's update: %d %s; want 200 for web with an expiry", status, body)
	}
	if status, body, _ := ada.do(http.MethodPatch, "/api/workspaces/web", `{"size":"huge"}`); status != http.StatusBadRequest || !strings.Contains(body, control.ErrUnknownSize.Error()) {
		t.Errorf("an unknown size: %d %s; want 400 with %q", status, body, control.ErrUnknownSize)
	}
}

func TestWebDeleteNeedsTheNameConfirmed(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", createWeb)
	if status, body, _ := ada.do(http.MethodDelete, "/api/workspaces/web", ""); status != http.StatusBadRequest {
		t.Errorf("an unconfirmed delete: %d %s; want 400", status, body)
	}
	if status, _, _ := ada.do(http.MethodGet, "/api/workspaces/web", ""); status != http.StatusOK {
		t.Errorf("the workspace is gone after an unconfirmed delete: %d", status)
	}
}

func TestWebCreateIsRefusedOverQuotaAsMCPIs(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	for _, name := range []string{"one", "two"} {
		if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"name":"`+name+`","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`); status != http.StatusCreated {
			t.Fatalf("create %s: %d %s", name, status, body)
		}
	}
	status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"name":"three","image":"ghcr.io/harville-labs/hatch/workspace:latest"}`)
	if status != http.StatusBadRequest || !strings.Contains(body, control.ErrQuota.Error()) {
		t.Errorf("a third workspace past a quota of two: %d %s; want 400 with %q", status, body, control.ErrQuota)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"name":"x","image":"ghcr.io/harville-labs/hatch/workspace","color":"red"}`); status != http.StatusBadRequest || !strings.Contains(body, "color") {
		t.Errorf("a body with an unknown field: %d %s; want 400 naming it", status, body)
	}
}

func TestWebRefusesACrossOriginWrite(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	for name, header := range map[string][2]string{
		"another Origin":            {"Origin", "https://evil.example.com"},
		"a cross-site fetch":        {"Sec-Fetch-Site", "cross-site"},
		"a same-site, other origin": {"Sec-Fetch-Site", "same-site"},
	} {
		if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", createWeb, header[0], header[1]); status != http.StatusForbidden {
			t.Errorf("%s: %d %s; want 403", name, status, body)
		}
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces", ""); body != "{\"workspaces\":[]}\n" {
		t.Errorf("a refused cross-origin create made a workspace: %s", body)
	}
}

func TestWebRefreshesAnExpiredIDTokenOnce(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	before := ada.cookie("hatch_session")
	h.clock.Advance(2 * time.Hour)

	status, body, header := ada.do(http.MethodGet, "/api/session", "")
	if status != http.StatusOK || !strings.Contains(body, `"user":"ada"`) {
		t.Fatalf("a session whose ID token expired: %d %s; want it refreshed", status, body)
	}
	if !strings.Contains(header.Get("Set-Cookie"), "hatch_session=") || ada.cookie("hatch_session") == before {
		t.Errorf("the refresh didn't re-seal the session cookie: %q", header.Get("Set-Cookie"))
	}
	if status, _, header := ada.do(http.MethodGet, "/api/session", ""); status != http.StatusOK || header.Get("Set-Cookie") != "" {
		t.Errorf("the refreshed session: %d, Set-Cookie %q; want 200 with no second refresh", status, header.Get("Set-Cookie"))
	}

	stale := h.browser(t)
	stale.setCookie("hatch_session", before)
	if status, body, _ := stale.do(http.MethodGet, "/api/session", ""); status != http.StatusUnauthorized {
		t.Errorf("the old cookie, whose refresh token the issuer rotated away: %d %s; want 401", status, body)
	}
}

func TestWebSignOutEndsTheSession(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	if status, _, _ := ada.do(http.MethodPost, "/auth/logout", ""); status != http.StatusNoContent {
		t.Fatalf("POST /auth/logout: %d", status)
	}
	if status, _, _ := ada.do(http.MethodGet, "/api/session", ""); status != http.StatusUnauthorized {
		t.Errorf("GET /api/session after signing out: %d; want 401", status)
	}
}

func TestWebServesTheAppWithItsSecurityHeaders(t *testing.T) {
	h := newWebHarness(t, webSecret)
	b := h.browser(t)
	for _, tt := range []struct{ path, body, cache string }{
		{"/", indexHTML, "no-cache"},
		{"/workspaces/web", indexHTML, "no-cache"},
		{"/_app/immutable/app.js", "console.log(1)", "public, max-age=31536000, immutable"},
	} {
		status, body, header := b.do(http.MethodGet, tt.path, "")
		if status != http.StatusOK || body != tt.body || header.Get("Cache-Control") != tt.cache {
			t.Errorf("GET %s: %d %q, Cache-Control %q; want %q with %q", tt.path, status, body, header.Get("Cache-Control"), tt.body, tt.cache)
		}
		for name, want := range map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "same-origin",
			"Content-Security-Policy": "frame-ancestors 'none'; base-uri 'none'",
		} {
			if got := header.Get(name); got != want {
				t.Errorf("GET %s: %s %q, want %q", tt.path, name, got, want)
			}
		}
	}
	if status, body, _ := b.do(http.MethodGet, "/api/nothing", ""); status != http.StatusNotFound || !strings.Contains(body, `"error"`) {
		t.Errorf("GET /api/nothing: %d %s; want a JSON 404", status, body)
	}
}
