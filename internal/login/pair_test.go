package login_test

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/login/logintest"
)

const relay = "https://a9220d1e43f54ae6.xgjkbt76bmkk.opentunnel.xyz"

func pairCall(t *testing.T, srv *httptest.Server, harness, token string) (int, http.Header, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/"+harness+"/pair", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(body)
}

func connected(w *login.Workspace, states map[string]string) {
	w.States = func() map[string]string { return states }
}

func stateFiles(t *testing.T, home string) []string {
	t.Helper()
	var files []string
	_ = filepath.WalkDir(filepath.Join(home, ".local/state/hatch"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			files = append(files, path+"="+string(data))
		}
		return nil
	})
	return files
}

func TestTheSignInServerPairsOpenCodeFreshForTheTokensHolderOnlyWithNoStore(t *testing.T) {
	w, home, _ := workspaceWith(t, "opencode")
	connected(w, map[string]string{"opencode": "connected"})
	oc := logintest.StartOpenCode(t, home, relay)
	srv := httptest.NewServer(w.Handler(workspaceToken))
	defer srv.Close()
	before := stateFiles(t, home)

	if status, _, body := pairCall(t, srv, "opencode", "wrong"); status != http.StatusUnauthorized || oc.Pairs.Load() != 0 {
		t.Fatalf("a pairing with the wrong token: %d %s, and OpenCode handed out %d codes", status, body, oc.Pairs.Load())
	}
	for n := int64(1); n <= 2; n++ {
		status, header, body := pairCall(t, srv, "opencode", workspaceToken)
		var p login.Pairing
		_ = json.Unmarshal([]byte(body), &p)
		if status != http.StatusOK || p.URL != relay+"/auth/connect/"+logintest.Code(n) || p.ExpiresIn != 300 {
			t.Fatalf("pairing %d: %d %s", n, status, body)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Errorf("pairing %d: Cache-Control %q, want no-store", n, header.Get("Cache-Control"))
		}
	}
	if after := stateFiles(t, home); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("pairing changed the supervisor's state files: %q, was %q", after, before)
	}
	if status, _, raw := signInCall(t, srv, http.MethodGet, "/", workspaceToken); status != http.StatusOK || strings.Contains(raw, "auth/connect") {
		t.Errorf("the workspace's status after pairing: %d %s", status, raw)
	}
}

func TestPairingIsRefusedUntilOpenCodeIsConnectedOnItsRelay(t *testing.T) {
	for _, tt := range []struct {
		name, harness, state, relay string
		service                     bool
		want                        string
	}{
		{name: "still starting", harness: "opencode", state: "starting", relay: relay, service: true, want: "isn't connected"},
		{name: "no running service", harness: "opencode", state: "connected", relay: relay, want: "isn't connected"},
		{name: "relay not up", harness: "opencode", state: "connected", service: true, want: "relay isn't up"},
		{name: "a harness that doesn't pair", harness: "codex", state: "connected", relay: relay, service: true, want: "can't pair"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, home, _ := workspaceWith(t, "codex", "opencode")
			connected(w, map[string]string{tt.harness: tt.state})
			var oc *logintest.OpenCode
			if tt.service {
				oc = logintest.StartOpenCode(t, home, tt.relay)
			}
			srv := httptest.NewServer(w.Handler(workspaceToken))
			defer srv.Close()
			status, header, body := pairCall(t, srv, tt.harness, workspaceToken)
			if status != http.StatusConflict || !strings.Contains(body, tt.want) || header.Get("Cache-Control") != "no-store" {
				t.Errorf("%d %q (Cache-Control %q), want 409 saying %q", status, body, header.Get("Cache-Control"), tt.want)
			}
			if oc != nil && oc.Pairs.Load() != 0 {
				t.Errorf("OpenCode handed out %d codes", oc.Pairs.Load())
			}
		})
	}
}

func TestPairingSendsOpenCodesPasswordOnlyToLoopback(t *testing.T) {
	w, home, _ := workspaceWith(t, "opencode")
	connected(w, map[string]string{"opencode": "connected"})
	asked := 0
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer elsewhere.Close()
	dir := filepath.Join(home, ".local/state/opencode")
	_ = os.MkdirAll(dir, 0o700)
	for _, url := range []string{"http://10.0.0.7:49374", "https://example.com", "http://opencode:secret@127.0.0.1:49374", strings.Replace(elsewhere.URL, "127.0.0.1", "localhost", 1)} {
		state, _ := json.Marshal(map[string]string{"url": url, "password": "service-password"})
		_ = os.WriteFile(filepath.Join(dir, "service.json"), state, 0o600)
		srv := httptest.NewServer(w.Handler(workspaceToken))
		status, _, body := pairCall(t, srv, "opencode", workspaceToken)
		srv.Close()
		if status != http.StatusConflict || !strings.Contains(body, "loopback") {
			t.Errorf("a service at %s: %d %s, want 409", url, status, body)
		}
	}
	if asked != 0 {
		t.Errorf("hatch sent OpenCode's password to a server it named by host name")
	}
}

func TestParsePairingKeepsOnlyAOneTimeLinkThatExpiresSoon(t *testing.T) {
	ok := login.Pairing{URL: relay + "/auth/connect/Cjh7pairingCode_Bx9-Q", ExpiresIn: 300}
	if got, err := login.ParsePairing(ok); err != nil || got != ok {
		t.Fatalf("ParsePairing(%v) = %v, %v", ok, got, err)
	}
	for name, p := range map[string]login.Pairing{
		"plain http":      {URL: "http://127.0.0.1:49374/auth/connect/Cjh7pairingCode", ExpiresIn: 300},
		"another path":    {URL: relay + "/api/session", ExpiresIn: 300},
		"a query":         {URL: ok.URL + "?next=https://evil.example", ExpiresIn: 300},
		"a fragment":      {URL: ok.URL + "#x", ExpiresIn: 300},
		"user info":       {URL: "https://user:pw@example.com/auth/connect/Cjh7pairingCode", ExpiresIn: 300},
		"a short code":    {URL: relay + "/auth/connect/abc", ExpiresIn: 300},
		"an escaped code": {URL: relay + "/auth/connect/Cjh7pairing%2FCode", ExpiresIn: 300},
		"no expiry":       {URL: ok.URL},
		"a long expiry":   {URL: ok.URL, ExpiresIn: 601},
		"a control char":  {URL: ok.URL + "\n", ExpiresIn: 300},
	} {
		got, err := login.ParsePairing(p)
		if err == nil {
			t.Errorf("%s: ParsePairing(%v) = %v, want an error", name, p, got)
		} else if strings.Contains(err.Error(), "Cjh7pairing") {
			t.Errorf("%s: the error holds the link: %v", name, err)
		}
	}
}
