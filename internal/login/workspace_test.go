package login_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

const workspaceToken = "workspace-token"

// fakeCodex prints what codex-cli 0.177.4 prints for --device-auth, then signs
// in once $HOME/approve exists.
const fakeCodex = `#!/bin/sh
printf '\nWelcome to Codex [v\033[90m0.177.4\033[0m]\n'
echo "Follow these steps to sign in with ChatGPT using device code authorization:"
echo "1. Open this link in your browser and sign in to your account"
printf '   \033[94mhttps://auth.openai.com/codex/device\033[0m\n'
printf '2. Enter this one-time code \033[90m(expires in 15 minutes)\033[0m\n'
printf '   \033[94mYMD4-LLKBW\033[0m\n'
while [ ! -e "$HOME/approve" ]; do sleep 0.05; done
mkdir -p "$HOME/.codex" && echo '{"tokens":{}}' >"$HOME/.codex/auth.json"
echo "Successfully logged in"
`

// fakeT3 prints what t3 v0.1.16 prints for up --connect --headless, writes its
// credential once approved, and then fails to install its service.
const fakeT3 = `#!/bin/sh
echo "Sign in to T3 Connect. Open on any device:"
echo "  https://accounts.t3.codes/device?user_code=LFVJ-HDNB"
echo "Code: LFVJ-HDNB"
while [ ! -e "$HOME/approve" ]; do sleep 0.05; done
mkdir -p "$HOME/.t3/userdata/secrets" && echo key >"$HOME/.t3/userdata/secrets/cloud-relay-environment-credential.bin"
echo "Could not install the t3 service: systemd user manager not found"
exit 1
`

type ran struct {
	mu   sync.Mutex
	args [][]string
}

func (r *ran) run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.args = append(r.args, append([]string{name}, args...))
	return nil, nil
}

func workspaceWith(t *testing.T, harnesses ...string) (*login.Workspace, string, *ran) {
	t.Helper()
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"codex": fakeCodex, "t3": fakeT3} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r := &ran{}
	w := &login.Workspace{
		Home:   home,
		HomeFS: os.DirFS(home),
		Env:    fstest.MapFS{},
		States: func() map[string]string { return map[string]string{"codex": "waiting-login"} },
		Run:    r.run,
		Command: func(ctx context.Context, args []string) *exec.Cmd {
			ctx, cancel := context.WithCancel(ctx)
			context.AfterFunc(t.Context(), cancel)
			cmd := exec.CommandContext(ctx, filepath.Join(bin, args[0]), args[1:]...)
			cmd.Env = append(os.Environ(), "HOME="+home)
			return cmd
		},
		Wait:  time.Second,
		Grace: 100 * time.Millisecond,
	}
	for _, name := range harnesses {
		h, _ := login.HarnessNamed(name)
		w.Harnesses = append(w.Harnesses, h)
	}
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(home, "approve"), nil, 0o600) })
	return w, home, r
}

func signInCall(t *testing.T, srv *httptest.Server, method, path, token string) (int, login.HarnessStatus, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(`{"code":"x"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw json.RawMessage
	_ = json.NewDecoder(resp.Body).Decode(&raw)
	var st login.HarnessStatus
	_ = json.Unmarshal(raw, &st)
	return resp.StatusCode, st, string(raw)
}

func until(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func harnessStatus(w *login.Workspace, name string) login.HarnessStatus {
	for _, st := range w.Status(context.Background()).Harnesses {
		if st.Harness == name {
			return st
		}
	}
	return login.HarnessStatus{}
}

func TestADeviceSignInShowsItsURLAndCodeAndEndsSignedIn(t *testing.T) {
	w, home, _ := workspaceWith(t, "codex")
	srv := httptest.NewServer(w.Handler(workspaceToken))
	defer srv.Close()

	status, st, raw := signInCall(t, srv, http.MethodPost, "/codex/login", workspaceToken)
	if status != http.StatusOK || st.SignedIn != login.No || st.Login == nil || st.RemoteControl != "waiting-login" {
		t.Fatalf("start: %d %s", status, raw)
	}
	until(t, "the code shows", func() bool { return harnessStatus(w, "codex").Login.UserCode != "" })
	got := harnessStatus(w, "codex")
	if got.Login.URL != "https://auth.openai.com/codex/device" || got.Login.UserCode != "YMD4-LLKBW" || got.RemoteControl != "waiting-login" {
		t.Fatalf("pending sign-in = %+v %+v", got, got.Login)
	}

	if err := os.WriteFile(filepath.Join(home, "approve"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	until(t, "the sign-in ends", func() bool { return harnessStatus(w, "codex").Login.State == login.LoggedIn })
	if got := harnessStatus(w, "codex"); got.SignedIn != login.Yes {
		t.Errorf("after the sign-in: %+v", got)
	}
}

func TestASignInThatWritesItsLoginAndThenFailsCountsAsSignedIn(t *testing.T) {
	w, home, _ := workspaceWith(t, "t3")
	if _, err := w.Start(context.Background(), w.Harnesses[0]); err != nil {
		t.Fatal(err)
	}
	until(t, "the code shows", func() bool { return harnessStatus(w, "t3").Login.UserCode == "LFVJ-HDNB" })
	if err := os.WriteFile(filepath.Join(home, "approve"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	until(t, "t3 exits", func() bool { return harnessStatus(w, "t3").Login.State != login.Pending })
	if got := harnessStatus(w, "t3"); got.SignedIn != login.Yes || got.Login.State != login.LoggedIn {
		t.Errorf("t3 wrote its credential and failed to install its service: %+v %+v", got, got.Login)
	}
}

func TestASignInOverSSHShowsWithoutHatchRunningIt(t *testing.T) {
	w, home, _ := workspaceWith(t, "codex", "t3")
	if got := harnessStatus(w, "codex"); got.SignedIn != login.No || got.Login != nil {
		t.Fatalf("before: %+v", got)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex/auth.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := harnessStatus(w, "codex"); got.SignedIn != login.Yes {
		t.Errorf("after codex login over ssh: %+v", got)
	}
	if got := harnessStatus(w, "t3"); got.SignedIn != login.No {
		t.Errorf("t3 = %+v, want still signed out", got)
	}
}

func TestALoginOverSSHEndsAWebSignInStillWaiting(t *testing.T) {
	w, home, _ := workspaceWith(t, "codex")
	if _, err := w.Start(context.Background(), w.Harnesses[0]); err != nil {
		t.Fatal(err)
	}
	until(t, "the web sign-in waits", func() bool { return harnessStatus(w, "codex").Login.UserCode != "" })
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex/auth.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := harnessStatus(w, "codex"); got.SignedIn != login.Yes || got.Login == nil || got.Login.State != login.LoggedIn {
		t.Fatalf("after a login over ssh: %+v %+v", got, got.Login)
	}
}

func TestLogoutSignsOutAndStopsRemoteControl(t *testing.T) {
	w, home, r := workspaceWith(t, "codex", "t3")
	t3 := filepath.Join(home, ".t3/userdata/secrets/cloud-relay-environment-credential.bin")
	if err := os.MkdirAll(filepath.Dir(t3), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(t3, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, h := range w.Harnesses {
		if err := w.Logout(context.Background(), h); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(t3); err != nil || info.Size() != 0 {
		t.Errorf("t3's credential after logout: %v, %v; want emptied in place", info, err)
	}
	want := [][]string{
		{"codex", "logout"}, {"tmux", "kill-session", "-t", "=remote-control-codex"},
		{"tmux", "kill-session", "-t", "=remote-control-t3"},
	}
	if !slices.EqualFunc(r.args, want, slices.Equal) {
		t.Errorf("ran %q, want %q", r.args, want)
	}
}

func TestTheWorkspaceServesOnlyTheTokensHolderAndItsOwnHarnesses(t *testing.T) {
	w, _, _ := workspaceWith(t, "codex", "opencode")
	srv := httptest.NewServer(w.Handler(workspaceToken))
	defer srv.Close()
	if status, _, _ := signInCall(t, srv, http.MethodGet, "/", "wrong"); status != http.StatusUnauthorized {
		t.Errorf("a wrong token: %d, want 401", status)
	}
	if status, _, _ := signInCall(t, srv, http.MethodPost, "/t3/login", workspaceToken); status != http.StatusNotFound {
		t.Errorf("a harness the workspace doesn't run: %d, want 404", status)
	}
	if status, _, _ := signInCall(t, srv, http.MethodPost, "/opencode/login", workspaceToken); status != http.StatusConflict {
		t.Errorf("opencode, which hatch can't sign in: %d, want 409", status)
	}
}

func TestCheckReadsTheWorkspacesOwnLogin(t *testing.T) {
	codex, _ := login.HarnessNamed("codex")
	opencode, _ := login.HarnessNamed("opencode")
	list := func(out string, err error) login.Run {
		return func(context.Context, string, ...string) ([]byte, error) { return []byte(out), err }
	}
	opencodeWith := func(models string, err error) login.Run {
		return func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if !slices.Contains(args, "--standalone") {
				t.Errorf("opencode %v would start OpenCode's background service, which keeps the workspace awake", args)
			}
			if args[0] == "auth" {
				return []byte("No authenticated integrations\n"), nil
			}
			return []byte(models), err
		}
	}
	none := fstest.MapFS{}
	cases := []struct {
		name string
		h    login.Harness
		home fstest.MapFS
		env  fstest.MapFS
		run  login.Run
		want login.SignedIn
	}{
		{"no login file", codex, none, none, nil, login.No},
		{"an empty login file", codex, fstest.MapFS{".codex/auth.json": {}}, none, nil, login.No},
		{"a login file", codex, fstest.MapFS{".codex/auth.json": {Data: []byte("{}")}}, none, nil, login.Yes},
		{"opencode with no integration", opencode, none, none, opencodeWith("opencode/big-pickle\nopencode/flint-v1.1-free\n", nil), login.No},
		{"opencode with a keyless model server in its config", opencode, none, none, opencodeWith("lab/Qwen/Qwen3-Coder\nopencode/big-pickle\n", nil), login.Yes},
		{"opencode whose models can't be listed", opencode, none, none, opencodeWith("", errors.New("timed out")), login.Unknown},
		{"opencode with an integration", opencode, none, none, list("anthropic  oauth\n", nil), login.Yes},
		{"opencode with a provider key", opencode, none, fstest.MapFS{"ANTHROPIC_API_KEY": {Data: []byte("k")}}, list("", errors.New("not installed")), login.Yes},
		{"opencode that can't run", opencode, none, fstest.MapFS{"GH_TOKEN": {}}, list("", errors.New("not installed")), login.Unknown},
	}
	for _, c := range cases {
		if got := c.h.Check(context.Background(), c.home, c.env, c.run); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestStartingAgainReplacesASignInStillWaiting(t *testing.T) {
	w, _, _ := workspaceWith(t, "codex")
	var started []context.Context
	command := w.Command
	w.Command = func(ctx context.Context, args []string) *exec.Cmd {
		started = append(started, ctx)
		return command(ctx, args)
	}
	for range 2 {
		if _, err := w.Start(context.Background(), w.Harnesses[0]); err != nil {
			t.Fatal(err)
		}
	}
	if len(started) != 2 || started[0].Err() == nil || started[1].Err() != nil {
		t.Fatalf("started %d sign-ins; want the first stopped and the second running", len(started))
	}
}
