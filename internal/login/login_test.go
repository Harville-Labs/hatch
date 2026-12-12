package login_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

const authorize = "https://claude.ai/oauth/authorize?code=true&client_id=x&state=abc"

const fakeCLI = `#!/bin/sh
printf '\033[1mWelcome to Claude Code\033[0m\n'
echo "If the browser didn't open, visit:"
echo "` + authorize + `"
while read -r code; do
  case $code in
    good*) echo '{"claudeAiOauth":{}}' >"$CREDS"; echo "Login successful."; exit 0 ;;
    short) echo "That doesn't look like the full code. Copy all of it, including the # in the middle." ;;
    echo*) echo "OAuth error: invalid code $code"; exit 1 ;;
    silent) sleep 5 ;;
  esac
done
exit 3
`

func fake(t *testing.T) (*exec.Cmd, string) {
	t.Helper()
	dir := t.TempDir()
	cli := filepath.Join(dir, "claude")
	if err := os.WriteFile(cli, []byte(fakeCLI), 0o755); err != nil {
		t.Fatal(err)
	}
	creds := filepath.Join(dir, "credentials.json")
	cmd := exec.Command(cli, "auth", "login")
	cmd.Env = append(os.Environ(), "CREDS="+creds)
	return cmd, creds
}

func started(t *testing.T, wait time.Duration) (*login.Session, string) {
	t.Helper()
	cmd, creds := fake(t)
	s := login.NewSession(wait, 300*time.Millisecond)
	go s.Run(cmd)
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for s.Status().URL == "" {
		if time.Now().After(deadline) {
			t.Fatalf("no URL scraped; status %+v", s.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return s, creds
}

func TestSessionScrapesTheAuthorizeURLAndLogsInWithAGoodCode(t *testing.T) {
	s, creds := started(t, 5*time.Second)
	if got := s.Status(); got != (login.Status{State: login.Pending, URL: authorize}) {
		t.Fatalf("status = %+v, want pending with the authorize URL", got)
	}
	if got := s.Code("good#state"); got.State != login.LoggedIn || got.Message != "" {
		t.Fatalf("Code = %+v, want loggedIn", got)
	}
	if data, err := os.ReadFile(creds); err != nil || !strings.Contains(string(data), "claudeAiOauth") {
		t.Fatalf("credentials = %q, %v", data, err)
	}
	if got := s.Code("good#again"); got.State != login.LoggedIn {
		t.Fatalf("a code after the login ended = %+v, want the final status", got)
	}
}

func TestAMalformedCodeKeepsTheLoginPendingWithTheCLIsMessage(t *testing.T) {
	s, _ := started(t, 5*time.Second)
	got := s.Code("short")
	if got.State != login.Pending || got.URL != authorize || !strings.HasPrefix(got.Message, "That doesn't look like the full code.") {
		t.Fatalf("Code = %+v, want pending with the CLI's message", got)
	}
	if got := s.Code("good#state"); got.State != login.LoggedIn {
		t.Fatalf("a second code = %+v, want loggedIn", got)
	}
}

func TestARefusedCodeFailsWithTheCLIsMessageAndNeverTheCode(t *testing.T) {
	s, _ := started(t, 5*time.Second)
	const code = "echo-secret-code#xyz"
	got := s.Code(code)
	if got.State != login.Failed || strings.Contains(got.Message, code) || !strings.HasPrefix(got.Message, "OAuth error: invalid code") {
		t.Fatalf("Code = %+v, want failed with the CLI's message and the code redacted", got)
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("a failed login isn't done")
	}
}

func TestACodeTheCLIDoesntAnswerLeavesTheLoginPending(t *testing.T) {
	s, _ := started(t, 200*time.Millisecond)
	if got := s.Code("silent"); got.State != login.Pending || got.Message == "" {
		t.Fatalf("Code = %+v, want pending with a message", got)
	}
}

func TestACodeBeforeTheURLIsRefused(t *testing.T) {
	s := login.NewSession(time.Second, time.Second)
	if got := s.Code("good"); got.State != login.Pending || got.Message == "" {
		t.Fatalf("Code = %+v, want pending with a message", got)
	}
}

func TestACommandThatCantStartFails(t *testing.T) {
	s := login.NewSession(time.Second, time.Second)
	s.Run(exec.Command(filepath.Join(t.TempDir(), "missing")))
	if got := s.Status(); got.State != login.Failed || got.Message == "" {
		t.Fatalf("status = %+v, want failed", got)
	}
}

func call(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandlerServesOnlyTheTokensHolder(t *testing.T) {
	s, _ := started(t, 5*time.Second)
	h := login.Handler(s, "tok")
	for _, token := range []string{"", "other"} {
		if rec := call(t, h, http.MethodGet, "/", token, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET with token %q = %d, want 401", token, rec.Code)
		}
		if rec := call(t, h, http.MethodPost, "/code", token, `{"code":"good"}`); rec.Code != http.StatusUnauthorized {
			t.Fatalf("POST with token %q = %d, want 401", token, rec.Code)
		}
	}
	if s.Status().State != login.Pending {
		t.Fatal("an unauthorized code reached the CLI")
	}
	rec := call(t, h, http.MethodGet, "/", "tok", "")
	var st login.Status
	if err := json.NewDecoder(rec.Body).Decode(&st); err != nil || st.URL != authorize {
		t.Fatalf("GET = %+v, %v", st, err)
	}
	for _, body := range []string{`{"code":"a\nb"}`, `{"code":""}`, `{"code":"` + strings.Repeat("x", login.MaxCode+1) + `"}`} {
		if rec := call(t, h, http.MethodPost, "/code", "tok", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("POST %.20s = %d, want 400", body, rec.Code)
		}
	}
	rec = call(t, h, http.MethodPost, "/code", "tok", `{"code":" good#state \n"}`)
	if err := json.NewDecoder(rec.Body).Decode(&st); err != nil || st.State != login.LoggedIn {
		t.Fatalf("POST good code = %+v, %v", st, err)
	}
}

func TestParseStatusRefusesHostileAnswers(t *testing.T) {
	for _, st := range []login.Status{
		{State: "root"},
		{State: login.Pending, URL: "http://claude.ai/oauth"},
		{State: login.Pending, URL: "javascript:alert(1)"},
		{State: login.Pending, URL: "https://user:pw@claude.ai/"},
		{State: login.Pending, URL: "https://claude.ai/" + strings.Repeat("x", 5000)},
		{State: login.Failed, Message: strings.Repeat("x", 600)},
		{State: login.Failed, Message: "two\nlines"},
	} {
		if _, err := login.ParseStatus(st); err == nil {
			t.Errorf("ParseStatus accepted %+v", st)
		}
	}
	if _, err := login.ParseStatus(login.Status{State: login.Pending, URL: authorize}); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutEmptiesTheFileInPlace(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".credentials.json")
	if err := os.WriteFile(file, []byte(`{"token":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(file)
	if err := login.Logout(file); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(file)
	if err != nil || after.Size() != 0 {
		t.Fatalf("after logout: %v, %v", after, err)
	}
	if before.Sys().(*syscall.Stat_t).Ino != after.Sys().(*syscall.Stat_t).Ino {
		t.Fatal("logout replaced the file; a workspace binding it by subPath would keep the old one")
	}
	if err := login.Logout(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("logout of a missing file: %v", err)
	}
}
