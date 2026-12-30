package login_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

type supervisors struct {
	url   string
	taken chan string
}

func superviseHarnesses(t *testing.T, states map[string]string, working ...string) *supervisors {
	t.Helper()
	w, home, _ := workspaceWith(t, "claude", "codex", "t3")
	state := filepath.Join(home, ".local/state/hatch")
	for _, dir := range []string{state, filepath.Join(home, ".claude")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".claude/.credentials.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.States = func() map[string]string { return states }
	w.Busy = func(harness string) bool { return slices.Contains(working, harness) }
	srv := httptest.NewServer(w.Handler(workspaceToken))
	t.Cleanup(srv.Close)
	s := &supervisors{url: srv.URL, taken: make(chan string, 10)}
	go func() {
		for t.Context().Err() == nil {
			files, _ := filepath.Glob(filepath.Join(state, "*.reconnect"))
			for _, f := range files {
				if os.Remove(f) == nil {
					s.taken <- strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "remote-control-"), ".reconnect")
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return s
}

func (s *supervisors) reconnect(t *testing.T, harness, body, token string) (int, login.ReconnectOutcome) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, s.url+"/"+harness+"/reconnect", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out login.Reconnected
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out.Outcome
}

func (s *supervisors) asked() string {
	select {
	case h := <-s.taken:
		return h
	default:
		return ""
	}
}

func TestReconnectAsksTheHarnesssSupervisorAndSaysWhatHappened(t *testing.T) {
	for _, tt := range []struct {
		name, harness, state, body string
		working                    []string
		want                       login.ReconnectOutcome
		asked                      bool
	}{
		{"a connected harness", "claude", "connected", `{"force":false}`, nil, login.Reconnecting, true},
		{"no body", "claude", "connected", "", nil, login.Reconnecting, true},
		{"a failed harness", "claude", "failed", "{}", nil, login.Reconnecting, true},
		{"an agent that works before its harness reads connected", "claude", "starting", "{}", []string{"claude"}, login.Busy, false},
		{"a starting harness that uses no CPU", "claude", "starting", "{}", nil, login.Reconnecting, true},
		{"a failed harness, whose tries use the CPU", "claude", "failed", "{}", []string{"claude"}, login.Reconnecting, true},
		{"an agent that works", "claude", "connected", "{}", []string{"claude"}, login.Busy, false},
		{"an agent that works, forced", "claude", "connected", `{"force":true}`, []string{"claude"}, login.Reconnecting, true},
		{"another harness's agent works", "claude", "connected", "{}", []string{"codex"}, login.Reconnecting, true},
		{"a harness that waits for its login", "codex", "waiting-login", "{}", nil, login.NeedsSignIn, true},
		{"a login that is there already", "claude", "waiting-login", "{}", nil, login.Reconnecting, true},
		{"a failed install", "claude", "install-failed", "{}", nil, login.Installing, true},
		{"a running install", "claude", "installing", "{}", nil, login.Installing, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := superviseHarnesses(t, map[string]string{tt.harness: tt.state}, tt.working...)
			status, got := s.reconnect(t, tt.harness, tt.body, workspaceToken)
			if status != http.StatusOK || got != tt.want {
				t.Fatalf("reconnect = %d %q, want 200 %q", status, got, tt.want)
			}
			want := ""
			if tt.asked {
				want = tt.harness
			}
			if h := s.asked(); h != want {
				t.Fatalf("the supervisor of %q was asked, want %q", h, want)
			}
		})
	}
}

func TestReconnectNeedsTheTokenAHarnessAndAValidBody(t *testing.T) {
	s := superviseHarnesses(t, map[string]string{"claude": "connected"})
	for _, tt := range []struct {
		name, harness, body, token string
		want                       int
	}{
		{"another token", "claude", "{}", "another-token", http.StatusUnauthorized},
		{"a harness the workspace doesn't run", "opencode", "{}", workspaceToken, http.StatusNotFound},
		{"a body that isn't JSON", "claude", "yes", workspaceToken, http.StatusBadRequest},
	} {
		if status, _ := s.reconnect(t, tt.harness, tt.body, tt.token); status != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, status, tt.want)
		}
	}
	if h := s.asked(); h != "" {
		t.Errorf("a refused request still asked %s's supervisor", h)
	}
}

func TestAReconnectNobodyTakesIsWithdrawn(t *testing.T) {
	w, home, _ := workspaceWith(t, "claude")
	state := filepath.Join(home, ".local/state/hatch")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	claude, _ := login.HarnessNamed("claude")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if got, err := w.Reconnect(ctx, claude, false); !errors.Is(err, login.ErrNotTaken) {
		t.Fatalf("Reconnect = %q, %v; want ErrNotTaken", got, err)
	}
	if _, err := os.Stat(filepath.Join(state, "remote-control-claude.reconnect")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the request is still there, so the supervisor would restart claude later: %v", err)
	}
}
