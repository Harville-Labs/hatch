// Package logintest stands in for the servers hatch's sign-in server talks to
// inside a workspace, for tests.
package logintest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// OpenCode is a stand-in `opencode serve --service`: it writes the service
// file the real one writes into home, answers /api/info with Relay among its
// addresses, and /api/pair with a fresh code, only with its password.
type OpenCode struct {
	Relay    string
	Password string
	// Pairs counts the codes it handed out.
	Pairs atomic.Int64
	URL   string
}

// StartOpenCode runs an OpenCode on loopback for home, with relay as its
// public address, or none when relay is "".
func StartOpenCode(t *testing.T, home, relay string) *OpenCode {
	t.Helper()
	o := &OpenCode{Relay: relay, Password: "service-password"}
	srv := httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(srv.Close)
	o.URL = srv.URL
	dir := filepath.Join(home, ".local/state/opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(map[string]any{"id": "id", "version": "2.5.1", "url": srv.URL, "pid": 1, "password": o.Password})
	if err := os.WriteFile(filepath.Join(dir, "service.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	return o
}

func (o *OpenCode) serve(w http.ResponseWriter, r *http.Request) {
	if user, pass, ok := r.BasicAuth(); !ok || user != "opencode" || pass != o.Password {
		http.Error(w, `{"name":"UnauthorizedError"}`, http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/info":
		urls := []string{o.URL}
		if o.Relay != "" {
			urls = append(urls, o.Relay)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "2.5.1", "urls": urls})
	case r.Method == http.MethodPost && r.URL.Path == "/api/pair":
		n := o.Pairs.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": Code(n), "expires_in": 300})
	default:
		http.NotFound(w, r)
	}
}

// Code is the nth code an OpenCode hands out.
func Code(n int64) string {
	return "Cjh7pairingCode_" + string(rune('A'+n%26)) + "x9-Q"
}
