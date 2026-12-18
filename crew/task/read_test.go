package task

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/crew/harness"
)

func named(t *testing.T, name string) harness.Harness {
	t.Helper()
	h, err := harness.Named(name)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestReadTurnReadsEachCLIsRecordedOutput(t *testing.T) {
	for _, tc := range []struct {
		harness, session, answer string
		progress                 []string
	}{
		{"claude", "61e7e503-b9b2-4735-b8dc-0289544457c1", "ok", []string{"said: ok"}},
		{"codex", "01a28933-6eed-7450-904c-4044554ddb2b", "two", []string{"said: Running `echo hi`.", "ran /bin/zsh -lc 'echo hi'", "said: two"}},
		{"opencode", "ses_d76cc445fffeOULCPqCrElcByJ", "two", []string{"used shell", "said: two"}},
	} {
		t.Run(tc.harness, func(t *testing.T) {
			out, err := os.ReadFile("testdata/" + tc.harness + ".jsonl")
			if err != nil {
				t.Fatal(err)
			}
			got := ReadTurn(named(t, tc.harness), out)
			if got.Session != tc.session || got.Answer != tc.answer || got.Error != "" || !got.Done {
				t.Errorf("ReadTurn = session %q answer %q error %q done %v; want %q %q", got.Session, got.Answer, got.Error, got.Done, tc.session, tc.answer)
			}
			if !slices.Equal(got.Progress, tc.progress) {
				t.Errorf("progress = %q, want %q", got.Progress, tc.progress)
			}
		})
	}
}

func TestReadTurnReportsAClaudeSignInErrorAsTheTurnsError(t *testing.T) {
	out := `{"type":"system","subtype":"init","session_id":"s1"}
{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"s1"}`
	got := ReadTurn(named(t, "claude"), []byte(out))
	if got.Error != "Not logged in · Please run /login" || got.Answer != "" {
		t.Errorf("error %q answer %q", got.Error, got.Answer)
	}
}

func TestReadTurnReportsClaudeToolUseAsProgress(t *testing.T) {
	out := `{"type":"assistant","message":{"content":[{"type":"text","text":"Let me look."},{"type":"tool_use","name":"Bash","input":{"command":"ls"}}]}}`
	got := ReadTurn(named(t, "claude"), []byte(out))
	if !slices.Equal(got.Progress, []string{"said: Let me look.", "used Bash"}) {
		t.Errorf("progress = %q", got.Progress)
	}
}

func TestReadTurnReportsACodexFailure(t *testing.T) {
	out := `{"type":"thread.started","thread_id":"th"}
{"type":"error","message":"stream disconnected"}
{"type":"turn.failed","error":{"message":"usage limit reached"}}`
	got := ReadTurn(named(t, "codex"), []byte(out))
	if got.Error != "usage limit reached" || !got.Done {
		t.Errorf("error %q done %v", got.Error, got.Done)
	}
}

func TestReadTurnKeepsTheLastStepsOnly(t *testing.T) {
	var b strings.Builder
	for range 100 {
		b.WriteString(`{"type":"tool_use","sessionID":"s","part":{"type":"tool","tool":"shell"}}` + "\n")
	}
	got := ReadTurn(named(t, "opencode"), []byte(b.String()))
	if len(got.Progress) != MaxProgress {
		t.Errorf("%d steps, want %d", len(got.Progress), MaxProgress)
	}
}

func TestReadTurnSkipsGarbageAndOverlongLines(t *testing.T) {
	out := "not json\n" + `{"type":"text","sessionID":"s","part":{"type":"text","text":"` + strings.Repeat("x", 2<<20) + `"}}` + "\n" +
		`{"type":"text","sessionID":"s","part":{"type":"text","text":"done"}}`
	got := ReadTurn(named(t, "opencode"), []byte(out))
	if got.Answer != "done" {
		t.Errorf("answer %q", got.Answer)
	}
}

func TestCleanRemovesTerminalEscapesAndControlCharacters(t *testing.T) {
	got := Clean("\x1b[31mred\x1b[0m \x1b]8;;https://evil\x07link\x1b]8;;\x07\x00\x07 ok\nnext \xff", 100)
	if got != "red link ok\nnext�" {
		t.Errorf("Clean = %q", got)
	}
}

func TestCleanCutsAtARuneBoundary(t *testing.T) {
	got := Clean(strings.Repeat("é", 10), 9)
	if got != "ééé…" {
		t.Errorf("Clean = %q", got)
	}
}

func TestPullRequestsFindsGitHubAndGitLabLinksOnce(t *testing.T) {
	got := PullRequests("Opened https://github.com/o/r/pull/12.", "see https://github.com/o/r/pull/12 and https://gitlab.example.com/g/sub/r/-/merge_requests/3 not https://github.com/o/r/issues/4")
	want := []string{"https://github.com/o/r/pull/12", "https://gitlab.example.com/g/sub/r/-/merge_requests/3"}
	if !slices.Equal(got, want) {
		t.Errorf("PullRequests = %q, want %q", got, want)
	}
}

func TestParseStartChecksTheRepoBranchAndPrompt(t *testing.T) {
	names := harness.Names()
	for _, tc := range []struct {
		in  StartInput
		dir string
		ok  bool
	}{
		{StartInput{Harness: "claude", Prompt: "fix it"}, "", true},
		{StartInput{Harness: "claude", Prompt: "fix it", Repo: "https://github.com/o/hatch.git", Branch: "feat/x"}, "hatch", true},
		{StartInput{Harness: "codex", Prompt: "fix it", Repo: "git@github.com:o/r"}, "r", true},
		{StartInput{Harness: "gemini", Prompt: "fix it"}, "", false},
		{StartInput{Harness: "claude", Prompt: "  "}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Repo: "--upload-pack=touch /tmp/x"}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Repo: "file:///etc"}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Repo: "https://github.com/o/.."}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Repo: "https://github.com/o/r", Branch: "-b"}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Repo: "https://github.com/o/r", Branch: "a..b"}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Branch: "main"}, "", false},
		{StartInput{Harness: "claude", Prompt: "x", Workspace: "ws"}, "", false},
	} {
		got, err := ParseStart(tc.in, names)
		if (err == nil) != tc.ok || got.Dir != tc.dir {
			t.Errorf("ParseStart(%+v) = dir %q, err %v; want dir %q ok %v", tc.in, got.Dir, err, tc.dir, tc.ok)
		}
	}
}
