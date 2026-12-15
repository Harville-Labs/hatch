package login_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

// ghLogin prints what gh 2.107.0's `gh auth login --web` prints without a
// terminal, then what hatch-forge prints once the owner approved the code.
const ghLogin = `#!/bin/sh
echo '! Failed to copy one-time code to clipboard'
echo '! First copy your one-time code: 4F2A-9C1B'
echo 'Open this URL to continue in your web browser: https://github.com/login/device'
until [ -e "$APPROVED" ]; do sleep 0.05; done
echo '✓ Authentication complete.'
echo 'Linked as @octo-cat on github.com.'
`

func ghSession(t *testing.T) (*login.Session, string) {
	t.Helper()
	dir := t.TempDir()
	cli, approved := filepath.Join(dir, "hatch-forge"), filepath.Join(dir, "approved")
	if err := os.WriteFile(cli, []byte(ghLogin), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(cli)
	cmd.Env = append(os.Environ(), "APPROVED="+approved)
	s := login.NewSession(5*time.Second, 300*time.Millisecond).FindUserCode(login.DeviceCode).FindAccount(login.LinkedAccount)
	go s.Run(cmd)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	return s, approved
}

func await(t *testing.T, s *login.Session, done func(login.Status) bool) login.Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done(s.Status()) {
		if time.Now().After(deadline) {
			t.Fatalf("status %+v never arrived", s.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return s.Status()
}

func TestAGitHubDeviceLoginShowsTheCodeGhPrintsBeforeItsURLAndTheAccountItLinked(t *testing.T) {
	s, approved := ghSession(t)
	got := await(t, s, func(st login.Status) bool { return st.URL != "" && st.UserCode != "" })
	if got != (login.Status{State: login.Pending, URL: "https://github.com/login/device", UserCode: "4F2A-9C1B"}) {
		t.Fatalf("status = %+v, want pending with gh's URL and device code", got)
	}
	if err := os.WriteFile(approved, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got = await(t, s, func(st login.Status) bool { return st.State != login.Pending })
	if got.State != login.LoggedIn || got.Account != "octo-cat" || got.Message != "" {
		t.Fatalf("status = %+v, want loggedIn as octo-cat", got)
	}
	if _, err := login.ParseStatus(got); err != nil {
		t.Fatalf("ParseStatus(%+v) = %v", got, err)
	}
}

const glabLogin = `#!/bin/sh
echo 'Create a token at https://gitlab.example.com/-/user_settings/personal_access_tokens?name=hatch&scopes=api,write_repository'
read -r token
case $token in
  glpat-good) echo 'Linked as @ada.l on gitlab.example.com.'; exit 0 ;;
  *) echo "GitLab at gitlab.example.com refused the token $token: 401 Unauthorized"; exit 1 ;;
esac
`

func TestAGitLabTokenLinksTheAccountAndARefusedOneFailsWithoutRepeatingIt(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "hatch-forge")
	if err := os.WriteFile(cli, []byte(glabLogin), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		token   string
		state   login.State
		account string
	}{
		{"glpat-good", login.LoggedIn, "ada.l"},
		{"glpat-secret-bad", login.Failed, ""},
	} {
		s := login.NewSession(5*time.Second, time.Second).FindAccount(login.LinkedAccount)
		go s.Run(exec.Command(cli))
		await(t, s, func(st login.Status) bool { return st.URL != "" })
		got := s.Code(tt.token)
		if got.State != tt.state || got.Account != tt.account || strings.Contains(got.Message, tt.token) {
			t.Fatalf("Code(%s) = %+v, want %s as %q, the token never repeated", tt.token, got, tt.state, tt.account)
		}
	}
}

func TestParseHostTakesAHostnameOrTheForgesDefault(t *testing.T) {
	github, _ := login.ForgeNamed("github")
	for in, want := range map[string]string{"": "github.com", " GitHub.example.COM ": "github.example.com", "git.example.com:8443": "git.example.com:8443"} {
		if got, err := github.ParseHost(in); err != nil || got != want {
			t.Fatalf("ParseHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"https://github.com", "github.com/org", "localhost", "-github.com", "git hub.com", "github.com;id", "user@github.com", strings.Repeat("a.", 130) + "com"} {
		if got, err := github.ParseHost(in); !errors.Is(err, login.ErrHost) {
			t.Fatalf("ParseHost(%q) = %q, %v; want ErrHost", in, got, err)
		}
	}
}

func TestEachForgeLinksWithItsOwnScopesAndUnlinksItsHost(t *testing.T) {
	for _, f := range login.Forges {
		if got := f.LoginCommand("h.example"); !slices.Equal(got, []string{"hatch-forge", "login", f.Name, "h.example", strings.Join(f.Scopes, ",")}) {
			t.Fatalf("%s LoginCommand = %q", f.Name, got)
		}
		if got := f.LogoutCommand("h.example"); !slices.Equal(got, []string{"hatch-forge", "logout", f.Name, "h.example"}) {
			t.Fatalf("%s LogoutCommand = %q", f.Name, got)
		}
		if f.DeviceCode == (f.TokenPage != "") {
			t.Fatalf("%s must either show a device code or ask for a token from its token page", f.Name)
		}
	}
}

func TestParseStatusRefusesAnAccountThatIsntAUsername(t *testing.T) {
	for _, account := range []string{"@octo", "octo cat", "octo\n", "../x"} {
		if _, err := login.ParseStatus(login.Status{State: login.LoggedIn, Account: account}); !errors.Is(err, login.ErrStatus) {
			t.Fatalf("ParseStatus with account %q = %v, want ErrStatus", account, err)
		}
	}
}
