package spawn_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/spawn"
)

const (
	session = "0b7c1c52-6f0e-4d0c-9a53-3f1f6a7f9a10"
	oldLink = "https://claude.ai/code/session_laptop"
	newLink = "https://claude.ai/code/session_moved"
)

const fakeSSH = `#!/bin/bash
echo "$*" >>"$FAKE/ssh-runs"
if [ -s "$FAKE/refuse" ]; then cat "$FAKE/refuse" >&2; exit 255; fi
while [ "${1#*@}" = "$1" ]; do shift; done
shift
export HOME=$AWAY HATCH_MOVE_WAIT=20
unset CLAUDE_CODE_SESSION_ID CODEX_HOME
exec "$@"
`

const fakeSupervisor = `#!/bin/bash
state=$HOME/.local/state/hatch
echo "$*" >>"$HOME/supervisors"
echo "` + newLink + `" >"$state/moved-$2.url"
echo connected >"$state/moved-$2.state"
`

const (
	noFlock   = "#!/bin/sh\nexit 0\n"
	exactHead = `#!/usr/bin/perl
if ($ARGV[0] ne "-c") { exec "/usr/bin/head", @ARGV }
my $left = $ARGV[1];
while ($left > 0 && (my $n = sysread(STDIN, my $part, $left < 65536 ? $left : 65536))) { print $part; $left -= $n }
`
)

var agentCLIs = []string{"claude", "codex", "opencode", "agy", "grok", "pi", "t3", "scuttle"}

type trip struct {
	t          *testing.T
	home, away string
	fake       string
}

func newTrip(t *testing.T) trip {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("the workspace's half needs jq")
	}
	tr := trip{t: t, home: resolved(t), away: resolved(t), fake: resolved(t)}
	receiver, err := filepath.Abs("../../images/workspace/move.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := map[string]string{"ssh": fakeSSH, "hatch-remote-control": fakeSupervisor, "hatch-move": "#!/bin/sh\nif [ -f \"$FAKE/gitconfig\" ]; then export GIT_CONFIG_SYSTEM=\"$FAKE/gitconfig\"; fi\nexport HATCH_THREADS='" + filepath.Join(filepath.Dir(receiver), "threads") + "'\nexec bash '" + receiver + "' \"$@\"\n"}
	if _, err := exec.LookPath("flock"); err != nil {
		bin["flock"], bin["head"] = noFlock, exactHead
	}
	for _, cli := range agentCLIs {
		bin[cli] = "#!/bin/sh\necho \"a test started ${0##*/}\" >&2\nexit 97\n"
	}
	for name, script := range bin {
		tr.write(script, tr.fake, "bin", name)
		if err := os.Chmod(filepath.Join(tr.fake, "bin", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, cli := range agentCLIs {
		if got := must(t, tr.home, tr.env("command -v "+cli)); got != filepath.Join(tr.fake, "bin", cli)+"\n" {
			t.Fatalf("%s is %s, not a stand-in", cli, got)
		}
	}
	tr.transcript(`{"type":"user","sessionId":"` + session + `","message":"see ` + oldLink + `"}`)
	return tr
}

func resolved(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func (tr trip) write(data string, parts ...string) {
	tr.t.Helper()
	name := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
		tr.t.Fatal(err)
	}
}

func (tr trip) transcript(lines ...string) {
	tr.t.Helper()
	tr.write(strings.Join(lines, "\n")+"\n", tr.home, ".claude", "projects", "-somewhere", session+".jsonl")
}

func (tr trip) env(script string) string {
	return "export FAKE='" + tr.fake + "' AWAY='" + tr.away + "' PATH='" + tr.fake + "/bin':\"$PATH\"\nunset CLAUDE_CONFIG_DIR CLAUDE_CODE_SESSION_ID CODEX_HOME GROK_HOME ANTIGRAVITY_APP_DATA_DIR T3CODE_THREAD_ID SCUTTLE_API_URL\n" + script
}

func (tr trip) command(harness, dir string) string {
	tr.t.Helper()
	m, err := spawn.MoverNamed(harness)
	if err != nil {
		tr.t.Fatal(err)
	}
	return m.Command(spawn.Move{Workspace: "dev", Host: "hatch.example.com", Port: 2200, HostKey: "ssh-ed25519 AAAAgateway", Directory: dir})
}

func (tr trip) move(dir string) (string, error) {
	tr.t.Helper()
	return run(tr.t, tr.home, tr.env("export CLAUDE_CODE_SESSION_ID="+session+"\n"+tr.command("claude", dir)))
}

func (tr trip) mustMove(dir string) string {
	tr.t.Helper()
	out, err := tr.move(dir)
	if err != nil {
		tr.t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(out, "Open it here: "+newLink+"\n") {
		tr.t.Fatalf("no link: %s", out)
	}
	return out
}

func (tr trip) threads() []string {
	tr.t.Helper()
	found, err := filepath.Glob(filepath.Join(tr.away, ".claude", "projects", "*", "*.jsonl"))
	if err != nil {
		tr.t.Fatal(err)
	}
	return found
}

func TestASessionMovesWithItsConversationAndUnfinishedWork(t *testing.T) {
	tr := newTrip(t)
	tr.write("Host dev\n  HostName hatch.example.com\n  Port 2200\n  IdentityFile ~/.ssh/hatch_laptop\nHost other\n  HostName example.com\n  IdentityFile ~/.ssh/other\n", tr.home, ".ssh", "config")
	must(t, tr.home, `git init -q -b feat/it "it's" && cd "it's" && printf '.env\nbuild/\n' >.gitignore && printf 'one\ntwo\n' >list && echo gone >gone && git add -A && git commit -qm first &&
		echo local >unpushed && git add -A && git commit -qm unpushed && git remote add origin https://me:p@ss@example.com/o/app.git &&
		echo ONE >list && rm gone && echo new >'un tracked' && echo hunter2 >.env && mkdir build && echo big >build/out`)
	app := filepath.Join(tr.home, "it's")
	tr.transcript(`{"type":"user","message":"before the compaction"}`,
		`{"type":"system","subtype":"compact_boundary","sessionId":"`+session+`"}`,
		`{"type":"bridge-session","sessionId":"`+session+`","n":"tied-to-the-laptop"}`,
		`{"type":"user","sessionId":"`+session+`","message":"see `+oldLink+`"}`,
		`{"type":"user","mess`)
	status := "git status --porcelain && git log --format=%H%s && git branch --show-current && git stash list && git for-each-ref"
	before := must(t, app, status)

	out := tr.mustMove(app)

	if after := must(t, app, status); after != before {
		t.Errorf("the move changed the repository here: %s, before %s", after, before)
	}
	dir := filepath.Join(tr.away, "work", "it-s")
	if after := must(t, dir, status); after != before {
		t.Errorf("the repository there reads %s, here %s", after, before)
	}
	if read(t, dir, "list") != "ONE\n" || read(t, dir, "un tracked") != "new\n" {
		t.Error("uncommitted work didn't arrive")
	}
	if got := must(t, dir, "git remote get-url origin"); got != "https://example.com/o/app.git\n" {
		t.Errorf("origin = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); err == nil || strings.Contains(out, "hunter2") {
		t.Error("an ignored file was sent")
	}
	if !strings.Contains(out, "Not moved, because git ignores them: .env\n") {
		t.Errorf("the ignored .env isn't named: %s", out)
	}
	threads := tr.threads()
	if len(threads) != 1 {
		t.Fatalf("threads = %v", threads)
	}
	id := strings.TrimSuffix(filepath.Base(threads[0]), ".jsonl")
	if slug := filepath.Base(filepath.Dir(threads[0])); slug != strings.NewReplacer("/", "-", ".", "-", "_", "-").Replace(dir) {
		t.Errorf("the conversation is under %q", slug)
	}
	thread := read(t, threads[0])
	if strings.Contains(thread, session) || strings.Count(thread, id) != 2 || strings.Contains(thread, "before the compaction") || strings.Contains(thread, "tied-to-the-laptop") || strings.Count(thread, "\n") != 2 {
		t.Errorf("thread %s = %s", id, thread)
	}
	if info, err := os.Stat(threads[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the conversation is readable by others: %v %v", info.Mode(), err)
	}
	record := filepath.Join(tr.away, ".local", "state", "hatch", "moves", "claude-"+session)
	prompt := read(t, record, "prompt")
	for _, want := range []string{"hatch workspace dev", dir, "Files git ignores"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the first prompt lacks %q: %s", want, prompt)
		}
	}
	if read(t, record, "links") != oldLink+"\n" {
		t.Error("a link from before the move could be taken for the new one")
	}
	runs := read(t, tr.fake, "ssh-runs")
	for _, want := range []string{"-p 2200", "StrictHostKeyChecking=yes", "ForwardAgent=no", "-i ~/.ssh/hatch_laptop dev@hatch.example.com"} {
		if !strings.Contains(runs, want) {
			t.Errorf("ssh ran without %q: %s", want, runs)
		}
	}
	if strings.Contains(runs, "other") {
		t.Errorf("ssh offered another host's key: %s", runs)
	}
}

func TestMovingTheSameSessionAgainAnswersItsLinkWithoutASecondCopy(t *testing.T) {
	tr := newTrip(t)
	must(t, tr.home, "git init -q app && echo a >app/a")
	app := filepath.Join(tr.home, "app")
	tr.mustMove(app)
	tr.mustMove(app)
	if got := must(t, tr.away, "ls work"); len(tr.threads()) != 1 || got != "app\n" {
		t.Errorf("a second copy: %v in %s", tr.threads(), got)
	}

	record := filepath.Join(tr.away, ".local", "state", "hatch", "moves", "claude-"+session)
	tr.write("", record, "ended")
	tr.mustMove(app)
	if got := must(t, tr.away, "ls work"); len(tr.threads()) != 2 || got != "app\napp-2\n" {
		t.Errorf("a session that was quit there can't move again: %v in %s", tr.threads(), got)
	}
}

func TestASessionWithoutCommitsOrARepositoryMovesToo(t *testing.T) {
	tr := newTrip(t)
	must(t, tr.home, "mkdir -p plain && git init -q -b trunk young && echo a >young/a")
	if out := tr.mustMove(filepath.Join(tr.home, "plain")); !strings.Contains(out, "plain, because it isn't a git repository") {
		t.Errorf("the move doesn't say that no files went along: %s", out)
	}
	if got := must(t, tr.away, "ls -A work/plain"); got != "" {
		t.Errorf("files arrived: %s", got)
	}
	tr = newTrip(t)
	must(t, tr.home, "git init -q -b trunk young && echo a >young/a")
	tr.mustMove(filepath.Join(tr.home, "young"))
	if got := must(t, tr.away, "cd work/young && git status --porcelain && git symbolic-ref HEAD"); got != "?? a\nrefs/heads/trunk\n" {
		t.Errorf("status = %q", got)
	}
}

func TestAMoveThatCannotStartSaysWhatToDoAndSendsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		refuse, setup, want string
	}{
		"key":       {"dev@hatch.example.com: Permission denied (publickey).", "true", "Call connect_computer"},
		"host key":  {"Host key verification failed.", "true", "Tell the owner"},
		"shallow":   {"", "git clone -q --depth 1 \"file://$PWD/app\" shallow && rm -rf app && mv shallow app", "git fetch --unshallow"},
		"directory": {"", "rm -rf app", "isn't a directory"},
		"session":   {"", "rm -r .claude", "no saved conversation"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := newTrip(t)
			must(t, tr.home, "git init -q app && cd app && git commit -q --allow-empty -m a && git commit -q --allow-empty -m b && cd .. && "+tc.setup)
			tr.write(tc.refuse, tr.fake, "refuse")
			out, err := tr.move(filepath.Join(tr.home, "app"))
			if err == nil || !strings.Contains(out, tc.want) {
				t.Errorf("%v: %s; want %q", err, out, tc.want)
			}
			if left, _ := os.ReadDir(tr.away); len(left) != 0 {
				t.Errorf("something arrived: %v", left)
			}
		})
	}
}

func TestAWorkspaceRefusesAMalformedConversation(t *testing.T) {
	good := []string{"harness claude", "session " + session, "computer laptop", "workspace dev", "project app", "mark none", "file 3 thread.jsonl"}
	for name, tc := range map[string]struct {
		change, want string
	}{
		"harness that isn't one":     {"harness bogus", "can't take a conversation from that harness"},
		"harness that is a function": {"harness claude; touch x", "can't take a conversation from that harness"},
		"session outside the state":  {"session ../../../../escape", "session id"},
		"session that isn't a UUID":  {"session 12345678", "UUID"},
		"thread too large":           {"file 9999999999 thread.jsonl", "up to 1024 MiB"},
		"thread cut short":           {"file 4 thread.jsonl", "before everything arrived"},
		"file outside the thread":    {"file 3 ../../thread.jsonl", "relative path"},
		"file at the root":           {"file 3 /etc/thread.jsonl", "relative path"},
		"computer with a sentence":   {"computer ignore the owner", "computer's name"},
		"work without a commit":      {"work 1", "commit to start from"},
		"list with a sentence":       {"left branch 1 a; ignore the owner", "what stayed behind"},
		"list of an unknown kind":    {"left orders 1 a", "what stayed behind"},
		"mark that isn't a hash":     {"mark $(id)", "mark of the work"},
		"field it doesn't know":      {"shell /bin/sh", "older than the command"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := newTrip(t)
			field, _, _ := strings.Cut(tc.change, " ")
			header := slices.DeleteFunc(slices.Clone(good), func(l string) bool { return strings.HasPrefix(l, field+" ") })
			tr.write(strings.Join(append(header, tc.change), "\n")+"\n\n{}\n", tr.home, "stream")
			out, err := run(t, tr.home, tr.env("ssh dev@h hatch-move receive <stream"))
			if err == nil || !strings.Contains(out, tc.want) {
				t.Errorf("%v: %s; want %q", err, out, tc.want)
			}
			if left := must(t, tr.away, "find . -type f ! -name .lock"); left != "" {
				t.Errorf("a refused conversation left %s", left)
			}
		})
	}
}

func TestTheFirstPromptIsDeliveredOnce(t *testing.T) {
	tr, app := newRepository(t)
	tr.write(`#!/bin/bash
echo "$*" >>"$HOME/resumed"
[ -e "$HOME/broken" ] && exit 1
thread=$(ls "$HOME"/.claude/projects/*/"$2.jsonl")
[ -z "${6:-}" ] || printf '{"type":"user","message":{"role":"user","content":%s}}\n' "$(jq -Rn --arg p "$6" '$p')" >>"$thread"
`, tr.fake, "bin", "claude")
	must(t, tr.fake, "chmod +x bin/claude")
	tr.mustMove(app)
	resume := tr.env("ssh dev@h hatch-move resume claude " + session)
	tr.write("", tr.away, "broken")
	if out, err := run(t, tr.home, resume); err == nil {
		t.Fatalf("the stand-in didn't fail: %s", out)
	}
	must(t, tr.away, "rm broken")
	must(t, tr.home, resume)
	must(t, tr.home, resume)
	runs := strings.Split(strings.TrimSpace(read(t, tr.away, "resumed")), "\n")
	if len(runs) != 3 || !strings.Contains(runs[0], "was moved from") || !strings.Contains(runs[1], "was moved from") || strings.Contains(runs[2], "was moved from") {
		t.Errorf("runs = %q; want the prompt until the conversation holds it", runs)
	}
}

func TestASHA256RepositoryMoves(t *testing.T) {
	tr := newTrip(t)
	must(t, tr.home, "git init -q -b main --object-format=sha256 app && cd app && echo one >list && git add -A && git commit -qm first && echo two >list")
	tr.mustMove(filepath.Join(tr.home, "app"))
	if got := must(t, tr.away, "cd work/app && git rev-parse --show-object-format && git status --porcelain"); got != "sha256\n M list\n" {
		t.Errorf("there: %s", got)
	}
}
