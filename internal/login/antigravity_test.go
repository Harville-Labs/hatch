package login_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/Harville-Labs/hatch/internal/login"
)

// fakeAgy prints what agy 1.5.30 prints for login --no-browser on pipes, signs
// in when it reads the code good-code, and answers login --status and logout
// with the exit codes agy documents.
const fakeAgy = `#!/bin/sh
signed="$HOME/.agy-signed-in"
case "$1 $2" in
"login --status") [ -e "$signed" ] && exit 0; echo "Error: not signed in; run 'agy login' to sign in" >&2; exit 1 ;;
"logout ") rm -f "$signed"; exit 0 ;;
esac
echo "Open this URL in a browser to sign in with Google:"
echo
echo "  https://accounts.google.com/o/oauth2/auth?access_type=offline&client_id=stand-in&response_type=code&state=s"
echo
printf 'Paste the authorization code (or full callback URL) and press Enter: '
read -r code
[ "$code" = good-code ] || { echo "Error: invalid authorization code"; exit 1; }
: >"$signed"
echo "Signed in."
`

func antigravityWorkspace(t *testing.T) (*login.Workspace, string) {
	t.Helper()
	w, home, _ := workspaceWith(t, "antigravity")
	agy := filepath.Join(home, "bin", "agy")
	if err := os.WriteFile(agy, []byte(fakeAgy), 0o755); err != nil {
		t.Fatal(err)
	}
	w.Run = func(ctx context.Context, _ string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, agy, args...)
		cmd.Env = append(os.Environ(), "HOME="+home)
		return cmd.Output()
	}
	w.States = func() map[string]string { return map[string]string{"antigravity": "waiting-login"} }
	return w, home
}

func TestAntigravityIsSignedInExactlyWhenAgyLoginStatusExitsZero(t *testing.T) {
	antigravity, _ := login.HarnessNamed("antigravity")
	exits := func(script string) login.Run {
		return func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "sh", "-c", script).Output()
		}
	}
	none := fstest.MapFS{}
	for _, c := range []struct {
		name string
		env  fstest.MapFS
		run  login.Run
		want login.SignedIn
	}{
		{"exit 0", none, exits("exit 0"), login.Yes},
		{"exit 1", none, exits("exit 1"), login.No},
		{"agy missing", none, exits("exit 127"), login.Unknown},
		{"a provider key doesn't sign it in", fstest.MapFS{"GEMINI_API_KEY": {Data: []byte("k")}}, exits("exit 1"), login.No},
	} {
		if got := antigravity.Check(context.Background(), none, c.env, c.run); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestAnAntigravitySignInShowsTheGoogleURLAndEndsSignedInOnAPastedCode(t *testing.T) {
	w, _ := antigravityWorkspace(t)
	h := w.Harnesses[0]
	if _, err := w.Start(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	until(t, "the URL shows", func() bool { return harnessStatus(w, "antigravity").Login.URL != "" })
	got := harnessStatus(w, "antigravity")
	if got.SignedIn != login.No || got.Login.URL != "https://accounts.google.com/o/oauth2/auth?access_type=offline&client_id=stand-in&response_type=code&state=s" {
		t.Fatalf("pending sign-in = %+v %+v", got, got.Login)
	}
	if st := w.Code(h, "good-code"); st.State != login.LoggedIn {
		t.Fatalf("after the code: %+v", st)
	}
	if got := harnessStatus(w, "antigravity"); got.SignedIn != login.Yes {
		t.Errorf("after the sign-in: %+v", got)
	}
}

func TestAntigravitySignOutRunsAgyLogoutAndStopsItsRemoteControl(t *testing.T) {
	w, _, r := workspaceWith(t, "antigravity")
	if err := w.Logout(context.Background(), w.Harnesses[0]); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(r.args, func(a []string) bool { return slices.Equal(a, []string{"agy", "logout"}) }) ||
		!slices.ContainsFunc(r.args, func(a []string) bool {
			return slices.Equal(a, []string{"tmux", "kill-session", "-t", "=remote-control-antigravity"})
		}) {
		t.Errorf("sign-out ran %v", r.args)
	}
}
