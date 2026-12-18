package task

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const runnerEnv = "CREW_TEST_RUNNER"

// TestMain runs a task's turn when the store launches this test binary as
// its runner, as `crew run-task` does.
func TestMain(m *testing.M) {
	if spec := os.Getenv(runnerEnv); spec != "" {
		dir, id, _ := strings.Cut(spec, "|")
		lock := os.NewFile(3, "alive.lock")
		defer lock.Close()
		if err := (Runner{Dir: dir, Home: os.Getenv("HOME")}).Run(context.Background(), ID(id)); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// standIn is a claude that answers in its real stream-json shape: it records
// its arguments, sleeps on "sleep", fails on "fail" and else answers what it
// was asked with a pull request link.
const standIn = `#!/bin/sh
echo "$*" >>"$HOME/claude-args"
prompt=$(cat)
echo '{"type":"system","subtype":"init","session_id":"s-1"}'
case $prompt in
  sleep) echo $$ >"$HOME/agent-pid"; sleep 30 ;;
  fail) echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in","session_id":"s-1"}'; exit 1 ;;
esac
printf '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]},"session_id":"s-1"}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"did %s: https://github.com/o/r/pull/7","session_id":"s-1"}\n' "$prompt"
`

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(standIn), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{Dir: filepath.Join(home, "state"), Work: filepath.Join(home, "work")}
	s.Launch = func(id ID) *exec.Cmd {
		cmd := exec.Command(self)
		cmd.Env = append(os.Environ(), runnerEnv+"="+s.Dir+"|"+string(id))
		return cmd
	}
	return s, home
}

func await(t *testing.T, s *Store, id string) View {
	t.Helper()
	v, err := s.Get(context.Background(), GetInput{ID: id, Wait: 20})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestATaskRunsTheAgentAndAFollowUpResumesItsSession(t *testing.T) {
	s, home := newStore(t)
	ctx := context.Background()
	v, err := s.Start(ctx, StartInput{Harness: "claude", Prompt: "fix the bug"})
	if err != nil {
		t.Fatal(err)
	}
	if v.State != Queued && v.State != Running {
		t.Fatalf("a new task is %s", v.State)
	}
	v = await(t, s, v.ID)
	if v.State != Succeeded || v.Answer != "did fix the bug: https://github.com/o/r/pull/7" || len(v.PullRequests) != 1 || v.Progress[0] != "used Bash" {
		t.Fatalf("task = %+v", v)
	}
	if state, _ := os.ReadFile(filepath.Join(s.Dir, v.ID, "state")); string(state) != "succeeded" {
		t.Errorf("state file holds %q", state)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, v.ID, "prompt-1")); !os.IsNotExist(err) {
		t.Errorf("the prompt file outlived the turn: %v", err)
	}

	if _, err := s.Send(ctx, SendInput{ID: v.ID, Prompt: "and add a test"}); err != nil {
		t.Fatal(err)
	}
	v = await(t, s, v.ID)
	if v.State != Succeeded || v.Turns != 2 || !strings.HasPrefix(v.Answer, "did and add a test") {
		t.Fatalf("follow-up = %+v", v)
	}
	args, _ := os.ReadFile(filepath.Join(home, "claude-args"))
	lines := strings.Split(strings.TrimSpace(string(args)), "\n")
	if len(lines) != 2 || strings.Contains(lines[0], "--resume") || !strings.HasSuffix(lines[1], "--resume s-1") {
		t.Errorf("claude ran with %q", lines)
	}
	list, err := s.List(ctx, ListInput{})
	if err != nil || len(list.Tasks) != 1 || list.Tasks[0].Result == "" {
		t.Errorf("List = %+v, %v", list, err)
	}
}

func TestAFailedTurnReportsTheAgentsError(t *testing.T) {
	s, _ := newStore(t)
	v, err := s.Start(context.Background(), StartInput{Harness: "claude", Prompt: "fail"})
	if err != nil {
		t.Fatal(err)
	}
	v = await(t, s, v.ID)
	if v.State != Failed || v.Error != "Not logged in" || v.Answer != "" {
		t.Fatalf("task = %+v", v)
	}
}

func TestAMissingCLIFailsWithHowToInstallIt(t *testing.T) {
	s, _ := newStore(t)
	v, err := s.Start(context.Background(), StartInput{Harness: "codex", Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	v = await(t, s, v.ID)
	if v.State != Failed || !strings.Contains(v.Error, "codex isn't installed") || !strings.Contains(v.Error, "crew doctor") {
		t.Fatalf("task = %+v", v)
	}
}

func TestCancelStopsTheAgentAndKeepsTheTaskCancelled(t *testing.T) {
	s, home := newStore(t)
	ctx := context.Background()
	v, err := s.Start(ctx, StartInput{Harness: "claude", Prompt: "sleep"})
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(home, "agent-pid")
	for deadline := time.Now().Add(10 * time.Second); ; {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the agent never started")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := s.Send(ctx, SendInput{ID: v.ID, Prompt: "more"}); err == nil {
		t.Error("a follow-up to a running task was accepted")
	}
	v, err = s.Cancel(ctx, IDInput{ID: v.ID})
	if err != nil || v.State != Cancelled {
		t.Fatalf("Cancel = %+v, %v", v, err)
	}
	pid, _ := os.ReadFile(pidFile)
	if exec.Command("kill", "-0", strings.TrimSpace(string(pid))).Run() == nil {
		t.Error("the agent still runs after cancel")
	}
	if v = await(t, s, v.ID); v.State != Cancelled {
		t.Errorf("after cancel the task is %s", v.State)
	}
}

func TestATaskWhoseRunnerIsGoneReadsAsFailed(t *testing.T) {
	s, _ := newStore(t)
	dir := filepath.Join(s.Dir, "taaaaaaaaaaaa")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "task.json"), []byte(`{"id":"taaaaaaaaaaaa","harness":"claude","dir":"/w","turns":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state"), []byte("running"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if state, _ := os.ReadFile(filepath.Join(dir, "state")); string(state) != "failed" {
		t.Errorf("state = %q", state)
	}
	v := await(t, s, "taaaaaaaaaaaa")
	if !strings.Contains(v.Error, "runner stopped") {
		t.Errorf("error = %q", v.Error)
	}
}

func TestGetRefusesAnIDThatIsNotATask(t *testing.T) {
	s, _ := newStore(t)
	for _, id := range []string{"../../etc", "taaaaaaaaaaab", ""} {
		if _, err := s.Get(context.Background(), GetInput{ID: id}); err == nil {
			t.Errorf("Get(%q) succeeded", id)
		}
	}
}
