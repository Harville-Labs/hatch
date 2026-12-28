package spawn_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/spawn"
)

const recordingCLI = `#!/bin/bash
case "$1 $2" in
"service status") echo http://127.0.0.1:1 ;;
"session export") cat "$FAKE/exports/$3.json" ;;
"session import") cp "$3" "$HOME/imported-$(basename "$3")" ;;
*) echo "$PWD|${0##*/} $*" >>"$HOME/resumed" ;;
esac
`

const (
	uuid = "01a2be9c-15cf-7952-9e61-d88a39fd8aa7"
	base = "01a2be9c-0000-7952-9e61-d88a39fd8aa7"
	oc   = "ses_d415f99cdffe5WNS27FDhJ8RIT"
)

type carried struct {
	env     string
	setup   func(trip)
	resume  string
	arrived func(t *testing.T, tr trip, dir string)
}

var conversations = map[string]carried{
	"codex": {
		env: "CODEX_THREAD_ID=" + uuid,
		setup: func(tr trip) {
			sessions := filepath.Join(tr.home, ".codex", "sessions", "2026", "12", "28")
			tr.write(`{"ordinal":0,"type":"session_meta","payload":{"id":"`+base+`","cwd":"/Users/ada/a-long-path-that-shrinks/app"}}`+"\n"+
				`{"ordinal":1,"type":"response_item","payload":{"text":"first"}}`+"\n"+
				`{"ordinal":2,"type":"response_item","payload":{"text":"after the fork"}}`+"\n", sessions, "rollout-2026-12-28T09-00-00-"+base+".jsonl")
			tr.write(`{"ordinal":2,"type":"session_meta","payload":{"id":"`+uuid+`","source":"exec","cwd":"/Users/ada/app","runtime_workspace_roots":["/Users/ada/app"],"history_base":{"thread_id":"`+base+`","end_ordinal_exclusive":2,"end_byte_offset":9999}}}`+"\n"+
				`{"ordinal":3,"type":"turn_context","payload":{"cwd":"/Users/ada/app","model":"m","approval_policy":"never","sandbox_policy":{"type":"danger-full-access"},"permission_profile":{"type":"disabled"}}}`+"\n"+
				`{"ordinal":4,"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"cwd":"/Users/ada/app","approval_policy":"never","approvals_reviewer":"user","permission_profile":{"type":"disabled"}}}}`+"\n"+
				`{"ordinal":5,"type":"resp`, sessions, "rollout-2026-12-28T10-00-00-"+uuid+".jsonl")
			tr.write(`{"id":"`+uuid+`","thread_name":"Fix the parser","updated_at":"x"}`+"\n", tr.home, ".codex", "session_index.jsonl")
			tr.write(`{"token":"hunter2"}`, tr.home, ".codex", "auth.json")
		},
		resume: "codex resume " + uuid + " --remote unix:///run/rc.sock -C DIR PROMPT",
		arrived: func(t *testing.T, tr trip, dir string) {
			sessions := filepath.Join(tr.away, ".codex", "sessions", "2026", "12", "28")
			parent := read(t, sessions, "rollout-2026-12-28T09-00-00-"+base+".jsonl")
			thread := read(t, sessions, "rollout-2026-12-28T10-00-00-"+uuid+".jsonl")
			for _, gone := range []string{"/Users/ada", "never", "danger-full-access", "disabled"} {
				if strings.Contains(parent+thread, gone) {
					t.Errorf("the thread still holds %q: %s", gone, thread)
				}
			}
			offset := must(t, sessions, "head -n 2 *"+base+".jsonl | wc -c | tr -d ' \n'")
			if !strings.Contains(thread, `"end_byte_offset":`+offset+`}`) || strings.Count(thread, dir) != 4 {
				t.Errorf("thread = %s; want its fork point at byte %s", thread, offset)
			}
			if got := read(t, tr.away, ".codex", "config.toml"); !strings.Contains(got, "[projects.\""+dir+"\"]\ntrust_level = \"trusted\"\n") {
				t.Errorf("config.toml = %s", got)
			}
		},
	},
	"opencode": {
		env: "OPENCODE_SESSION_ID=" + oc,
		setup: func(tr trip) {
			tr.write("{\n  \"info\": {\n    \"id\": \""+oc+"\",\n    \"parentID\": \"ses_parent\",\n    \"title\": \"Fix the parser\"\n  }\n}\n", tr.fake, "exports", oc+".json")
			tr.write("{\n  \"info\": {\n    \"id\": \"ses_parent\"\n  }\n}\n", tr.fake, "exports", "ses_parent.json")
		},
		resume: "opencode -s " + oc + " --prompt PROMPT",
		arrived: func(t *testing.T, tr trip, _ string) {
			if got := read(t, tr.away, "imported-98.json"); !strings.Contains(got, `"ses_parent"`) {
				t.Errorf("the parent session wasn't imported before its child: %s", got)
			}
			if got := read(t, tr.away, "imported-99.json"); !strings.Contains(got, oc) {
				t.Errorf("imported = %s", got)
			}
		},
	},
	"pi": {
		env: "PI_SESSION_ID=" + uuid + " PI_SESSION_FILE=\"$HOME/pi.jsonl\"",
		setup: func(tr trip) {
			tr.write(`{"type":"session","id":"`+uuid+`","cwd":"/Users/ada/app"}`+"\n"+`{"type":"model_change","provider":"openai"}`+"\n", tr.home, "pi.jsonl")
		},
		resume: "pi --approve --session FILE PROMPT",
		arrived: func(t *testing.T, tr trip, dir string) {
			slug := "--" + strings.ReplaceAll(strings.TrimPrefix(dir, "/"), "/", "-") + "--"
			if got := must(t, tr.away, "cat .pi/agent/sessions/'"+slug+"'/*_"+uuid+".jsonl"); !strings.Contains(got, `"cwd":"`+dir+`"`) || !strings.Contains(got, "model_change") {
				t.Errorf("thread = %s", got)
			}
			if got := read(t, tr.away, ".local", "state", "hatch", "moves", "pi-"+uuid, "provider"); got != "openai\n" {
				t.Errorf("provider = %q", got)
			}
		},
	},
	"grok": {
		env: "GROK_SESSION_ID=" + uuid,
		setup: func(tr trip) {
			saved := filepath.Join(tr.home, ".grok", "sessions", "%2FUsers%2Fada%2Fapp", uuid)
			tr.write(`{"info":{"id":"`+uuid+`","cwd":"/Users/ada/app"},"git_root_dir":"/Users/ada/app/","generated_title":"Fix the parser"}`, saved, "summary.json")
			tr.write("{}\n", saved, "chat_history.jsonl")
			tr.write("", saved, "chat_history.jsonl.lock")
			tr.write("out", saved, "terminal", "1.txt")
			tr.write("hunter2", tr.home, ".grok", "auth.json")
			if err := os.Symlink(filepath.Join(tr.home, ".grok", "auth.json"), filepath.Join(saved, "link")); err != nil {
				tr.t.Fatal(err)
			}
		},
		resume: "grok --trust --resume " + uuid + " PROMPT",
		arrived: func(t *testing.T, tr trip, dir string) {
			saved := filepath.Join(tr.away, ".grok", "sessions", strings.ReplaceAll(dir, "/", "%2F"), uuid)
			if got := must(t, saved, "find . -type f | sort | tr '\n' ' '"); got != "./chat_history.jsonl ./summary.json ./terminal/1.txt " {
				t.Errorf("files = %s", got)
			}
			if got := read(t, saved, "summary.json"); strings.Contains(got, "/Users/ada") || strings.Count(got, dir) != 2 {
				t.Errorf("summary.json = %s", got)
			}
		},
	},
	"antigravity": {
		env: "ANTIGRAVITY_CONVERSATION_ID=" + uuid,
		setup: func(tr trip) {
			home := filepath.Join(tr.home, ".gemini", "antigravity-cli")
			tr.write("plan\n", home, "brain", uuid, "plan.md")
			tr.write("hunter2", home, "oauth_creds.json")
			must(tr.t, tr.home, "mkdir -p '"+home+"/conversations' && python3 - '"+home+"/conversations/"+uuid+`.db' <<'PY'
import sqlite3, sys
old = b"file:///Users/ada/app"
workspace = b"\n" + bytes([len(old)]) + old
data = b"\n" + bytes([len(workspace)]) + workspace + b"\x10\x96\x01" + b"\x1a" + bytes([len(old) + 4]) + old + b"/sub"
c = sqlite3.connect(sys.argv[1])
c.execute("create table trajectory_metadata_blob (id text, data blob)")
c.execute("insert into trajectory_metadata_blob values ('main', ?)", (data,))
c.commit()
PY`)
		},
		resume: "agy --remote-control -r " + uuid + " -i PROMPT",
		arrived: func(t *testing.T, tr trip, dir string) {
			home := filepath.Join(tr.away, ".gemini", "antigravity-cli")
			if read(t, home, "brain", uuid, "plan.md") != "plan\n" {
				t.Error("the conversation's plan didn't arrive")
			}
			uri := "file://" + dir
			workspace := "\n" + string(rune(len(uri))) + uri
			want := "\n" + string(rune(len(workspace))) + workspace + "\x10\x96\x01" + "\x1a" + string(rune(len(uri)+4)) + uri + "/sub"
			got := must(t, home, "python3 -c 'import sqlite3,sys;sys.stdout.buffer.write(sqlite3.connect(\"conversations/"+uuid+".db\").execute(\"select data from trajectory_metadata_blob\").fetchone()[0])'")
			if len(uri) < 120 && got != want {
				t.Errorf("metadata = %q, want %q", got, want)
			}
		},
	},
}

func (tr trip) carry(harness, dir string) (string, error) {
	tr.t.Helper()
	return run(tr.t, tr.home, tr.env("export "+conversations[harness].env+"\n"+tr.command(harness, dir)))
}

func newCarried(t *testing.T, harness string) trip {
	t.Helper()
	tr := newTrip(t)
	must(t, tr.home, "git init -q app && echo a >app/a")
	conversations[harness].setup(tr)
	for _, cli := range []string{"codex", "opencode", "pi", "grok", "agy"} {
		tr.write(recordingCLI, tr.fake, "bin", cli)
		if err := os.Chmod(filepath.Join(tr.fake, "bin", cli), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tr
}

func TestEachHarnessesConversationArrivesAndResumesInItsNewDirectory(t *testing.T) {
	for harness, c := range conversations {
		t.Run(harness, func(t *testing.T) {
			t.Parallel()
			tr := newCarried(t, harness)
			out, err := tr.carry(harness, filepath.Join(tr.home, "app"))
			if refused := strings.Contains(out, "it gave no link"); refused != (harness == "antigravity") || (err != nil) != refused {
				t.Fatalf("%v: %s; want only Antigravity's to refuse a link to another site", err, out)
			}
			terminal := "ssh -t -p 2200 dev@hatch.example.com tmux attach -t moved-" + harness + "-"
			if shown := strings.Contains(out, terminal); shown != (harness == "pi" || harness == "grok" || harness == "antigravity") {
				t.Errorf("names its terminal: %t: %s", shown, out)
			}
			dir := filepath.Join(tr.away, "work", "app")
			if read(t, dir, "a") != "a\n" {
				t.Error("the repository didn't arrive")
			}
			id := strings.TrimSpace(must(t, tr.away, "ls .local/state/hatch/moves | sed 's/^"+harness+"-//'"))
			tr.write("/run/rc.sock", tr.away, ".local", "state", "hatch", "moves", harness+"-"+id, "socket")
			must(t, tr.home, tr.env("cd '"+dir+"' && ssh dev@h hatch-move resume "+harness+" "+id))
			c.arrived(t, tr, dir)
			resumed := read(t, tr.away, "resumed")
			prompt := "This conversation, \"Fix the parser\", was moved from the computer "
			if harness == "pi" || harness == "antigravity" {
				prompt = "This conversation was moved from the computer "
			}
			want := strings.NewReplacer("DIR", dir, "PROMPT", prompt).Replace(c.resume)
			before, after, _ := strings.Cut(want, "FILE")
			if !strings.HasPrefix(resumed, dir+"|"+before) || !strings.Contains(resumed, after) {
				t.Errorf("resumed with %s; want %s", resumed, want)
			}
			if got := must(t, tr.away, "grep -rl hunter2 . || true"); got != "" {
				t.Errorf("a login was sent: %s", got)
			}
			if got := must(t, tr.away, "find .codex/sessions .pi .grok .gemini .local -type f \\( -name '*.jsonl' -o -name '*.db' -o -name summary.json \\) -perm +077 2>/dev/null || true"); got != "" {
				t.Errorf("others can read the conversation: %s", got)
			}
		})
	}
}

func TestAConversationThatWasQuitThereIsNotOverwritten(t *testing.T) {
	for harness := range conversations {
		t.Run(harness, func(t *testing.T) {
			t.Parallel()
			tr := newCarried(t, harness)
			app := filepath.Join(tr.home, "app")
			if out, err := tr.carry(harness, app); err != nil && harness != "antigravity" {
				t.Fatalf("%v: %s", err, out)
			}
			must(t, tr.away, "for m in .local/state/hatch/moves/*/; do touch \"${m}ended\"; done")
			if out, err := tr.carry(harness, app); err == nil || !strings.Contains(out, "was quit here") {
				t.Errorf("%v: %s", err, out)
			}
			if got := must(t, tr.away, "ls work"); got != "app\n" {
				t.Errorf("work = %s", got)
			}
		})
	}
}

func TestASessionInsideAnotherAppIsSentToThatAppsMove(t *testing.T) {
	for env, want := range map[string]string{"T3CODE_THREAD_ID": "harness t3", "SCUTTLE_API_URL": "harness scuttle"} {
		tr := newCarried(t, "codex")
		out, err := run(t, tr.home, tr.env("export "+env+"=x "+conversations["codex"].env+"\n"+tr.command("codex", filepath.Join(tr.home, "app"))))
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v: %s; want %q", env, err, out, want)
		}
	}
}

func TestScuttleGetsTheRepositoryAloneAndOnlyOnce(t *testing.T) {
	tr := newTrip(t)
	must(t, tr.home, "git init -q app && echo a >app/a && mkdir plain")
	command := tr.env("export SCUTTLE_API_URL=x\n" + tr.command("scuttle", filepath.Join(tr.home, "app")))
	dir := filepath.Join(tr.away, "work", "app")
	for _, want := range []string{"Sent: the repository is now in workspace dev, in " + dir + ".", "The repository went to workspace dev earlier and is in " + dir + ". Nothing was sent now"} {
		if out := must(t, tr.home, command); !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
	if got := must(t, tr.away, "ls work; ls supervisors 2>/dev/null || true"); got != "app\n" {
		t.Errorf("a second copy or a session was started: %s", got)
	}
	if out, err := run(t, tr.home, tr.env(tr.command("scuttle", filepath.Join(tr.home, "plain")))); err == nil || !strings.Contains(out, "no files to send") {
		t.Errorf("%v: %s", err, out)
	}
}

func TestAnAppThatCarriesItsWorkNeedsNoCommand(t *testing.T) {
	m, err := spawn.MoverNamed("t3")
	if err != nil {
		t.Fatal(err)
	}
	if c := m.Command(spawn.Move{Workspace: "dev"}); c != "" {
		t.Errorf("command = %s", c)
	}
	next := m.Next("dev")
	for _, want := range []string{"find workspace dev", "ask the owner before you link", "Never accept it for them"} {
		if !strings.Contains(next, want) {
			t.Errorf("next lacks %q: %s", want, next)
		}
	}
}
