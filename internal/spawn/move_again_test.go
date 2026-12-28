package spawn_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	asked    = `{"type":"user","isSidechain":false,"sessionId":"` + session + `","message":{"role":"user","content":"%s"}}`
	ranTool  = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash"}]}}`
	toolSaid = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"Moved"}]},"toolUseResult":{}}`
	replied  = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}`
)

func says(prompt string) string { return fmt.Sprintf(asked, prompt) }

func newRepository(t *testing.T) (trip, string) {
	t.Helper()
	tr := newTrip(t)
	tr.transcript(says("fix the parser"), replied, says("I'm leaving, move this thread"), ranTool)
	must(t, tr.home, "git init -q -b main app && cd app && echo one >list && git add -A && git commit -qm first")
	return tr, filepath.Join(tr.home, "app")
}

func TestMovingAgainWithNewerWorkSaysItWasNotSent(t *testing.T) {
	for name, tc := range map[string]struct {
		change, want string
		thread       []string
	}{
		"commit":       {change: "echo two >list && git commit -qam second", want: "changes in the repository"},
		"changed file": {change: "echo two >list", want: "changes in the repository"},
		"new file":     {change: "echo new >new", want: "changes in the repository"},
		"branch":       {change: "git checkout -q -b other", want: "changes in the repository"},
		"messages": {change: "true", want: "later messages in this conversation", thread: []string{
			says("fix the parser"), replied, says("I'm leaving, move this thread"), ranTool, toolSaid, replied,
			says("I'm back, plan the release"), replied, says("leaving again, move this"), ranTool,
		}},
		"messages before a compaction": {change: "true", want: "later messages in this conversation", thread: []string{
			says("fix the parser"), replied, says("I'm leaving, move this thread"), ranTool, toolSaid, replied,
			says("I'm back, plan the release"), replied, `{"type":"system","subtype":"compact_boundary"}`,
			says("leaving again, move this"), ranTool,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, app := newRepository(t)
			tr.mustMove(app)
			must(t, tr.away, "cd work/app && echo there >list")
			must(t, app, tc.change)
			if tc.thread != nil {
				tr.transcript(tc.thread...)
			}
			out, err := tr.move(app)
			if err == nil {
				t.Error("the command succeeded")
			}
			for _, want := range []string{"Not moved: workspace dev already has this conversation", tc.want, "None of it was sent", "call move_session without workspace"} {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in: %s", want, out)
				}
			}
			if strings.Contains(out, "Moved: ") || strings.Contains(out, "Sending") {
				t.Errorf("it claims a move: %s", out)
			}
			if got := must(t, tr.away, "ls work && cat work/app/list"); got != "app\nthere\n" || len(tr.threads()) != 1 {
				t.Errorf("the workspace's copy changed: %s", got)
			}
		})
	}
}

func TestAnUnchangedRetrySaysItMovedEarlierAndSentNothing(t *testing.T) {
	first := []string{says("fix the parser"), replied, says("I'm leaving, move this thread"), ranTool}
	for name, later := range map[string][]string{
		"after a dropped connection": {toolSaid, ranTool},
		"when asked for the link":    {toolSaid, replied, says("what was the link?"), ranTool},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, app := newRepository(t)
			if out := tr.mustMove(app); !strings.Contains(out, "Moved: this conversation is now in workspace dev") {
				t.Errorf("out = %s", out)
			}
			tr.transcript(append(append([]string{}, first...), later...)...)
			out := tr.mustMove(app)
			for _, want := range []string{"This conversation moved to workspace dev earlier", "Nothing was sent now", "said here since then isn't there"} {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in: %s", want, out)
				}
			}
			if strings.Contains(out, "Moved: ") || strings.Contains(out, "Sending") {
				t.Errorf("it claims a move: %s", out)
			}
		})
	}
}

func TestLaterMessagesOfEachHarnessAreNotTakenForSent(t *testing.T) {
	for name, tc := range map[string]struct{ file, message string }{
		"codex":            {".codex/sessions/2026/12/28/rollout-2026-12-28T10-00-00-" + uuid + ".jsonl", `{"type":"event_msg","payload":{"type":"user_message","message":"go on"}}`},
		"codex of 2026-12": {".codex/sessions/2026/12/28/rollout-2026-12-28T10-00-00-" + uuid + ".jsonl", `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"1","content":[]}}}`},
		"pi":               {"pi.jsonl", `{"type":"message","message":{"role":"user","content":"go on"}}`},
		"grok":             {".grok/sessions/%2FUsers%2Fada%2Fapp/" + uuid + "/chat_history.jsonl", `{"type":"user","content":"go on"}`},
		"opencode":         {"", `    "type": "user"`},
	} {
		harness, _, _ := strings.Cut(name, " ")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := newCarried(t, harness)
			app, file := filepath.Join(tr.home, "app"), filepath.Join(tr.home, tc.file)
			if harness == "opencode" {
				file = filepath.Join(tr.fake, "exports", oc+".json")
			}
			say := func() {
				said := read(t, file)
				if harness == "opencode" {
					tr.write(fmt.Sprintf("%s,\n  \"%d\": {\n%s\n  }\n}\n", strings.TrimSuffix(said, "\n}\n"), len(said), tc.message), file)
				} else {
					tr.write(said+tc.message+"\n", file)
				}
			}
			say()
			if out, err := tr.carry(harness, app); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			say()
			if out, err := tr.carry(harness, app); err != nil || !strings.Contains(out, "Nothing was sent now") || strings.Contains(out, "can't tell") {
				t.Errorf("asked again: %v: %s", err, out)
			}
			say()
			if out, err := tr.carry(harness, app); err == nil || !strings.Contains(out, "newer work: later messages in this conversation.") {
				t.Errorf("after more work: %v: %s", err, out)
			}
		})
	}
}

func TestARetrySaysWhenItCannotTellWhetherTheConversationWentOn(t *testing.T) {
	tr := newCarried(t, "antigravity")
	app := filepath.Join(tr.home, "app")
	for _, want := range []string{"Moved: this conversation", "hatch can't tell for antigravity whether this conversation went on"} {
		if out, _ := tr.carry("antigravity", app); !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
}
