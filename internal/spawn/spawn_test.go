package spawn_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/spawn"
)

const id = task.ID("tabcdefghijkl")

func run(t *testing.T, home, script string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = home
	cmd.Env = append(cmd.Environ(), "HOME="+home, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func must(t *testing.T, home, script string) string {
	t.Helper()
	out, err := run(t, home, script)
	if err != nil {
		t.Fatalf("%s\n%v: %s", script, err, out)
	}
	return out
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func machine(t *testing.T, home, mcp string, state fstest.MapFS, clones bool) (spawn.Machine, *task.Store) {
	t.Helper()
	shell := func(ctx context.Context, args []string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Dir = home
		cmd.Env = append(cmd.Environ(), "HOME="+home, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false")
		return cmd
	}
	store := &task.Store{Dir: filepath.Join(home, "tasks"), Work: filepath.Join(home, "work"), Launch: func(task.ID) *exec.Cmd {
		return shell(context.Background(), []string{"bash", "-c", "true"})
	}}
	return spawn.Machine{Dir: mcp, Home: home, State: state, Clones: clones, Tasks: store, Shell: shell}, store
}

func give(t *testing.T, o spawn.Order, bundle []byte) string {
	t.Helper()
	dir := t.TempDir()
	files, err := o.Files(bundle)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func withClaude(t *testing.T, home string) {
	t.Helper()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func parent(t *testing.T) (home, origin string) {
	t.Helper()
	home, origin = t.TempDir(), filepath.Join(t.TempDir(), "app.git")
	must(t, home, "git init -q --bare -b main '"+origin+"' && git clone -q '"+origin+"' work/app 2>/dev/null; cd work/app && git checkout -q -B main && printf 'one\\ntwo\\nthree\\nfour\\nfive\\n' >list && echo .env >.gitignore && git add -A && git commit -qm first && git push -q origin main && git remote set-url origin https://x:hunter2@example.com/o/app.git")
	return home, origin
}

func TestWorkGoesToAnotherMachineAndComesBack(t *testing.T) {
	home, origin := parent(t)
	must(t, home, "cd work/app && echo local >unpushed && git add -A && git commit -qm unpushed && sed -i s/one/ONE/ list && echo new >'un tracked' && echo secret >.env")
	before := must(t, home, "cd work/app && git status --porcelain && git log --oneline && git diff --cached")
	must(t, home, spawn.Snapshot("work/app", "out", "helper"))
	if after := must(t, home, "cd work/app && git status --porcelain && git log --oneline && git diff --cached"); after != before {
		t.Errorf("the hand-over changed the repository: %s, before %s", after, before)
	}
	info, err := spawn.ParseInfo(read(t, home, "out", "info"))
	if err != nil || info.Origin != "https://example.com/o/app.git" || !strings.HasSuffix(info.Top, "work/app") {
		t.Fatalf("info = %+v, %v", info, err)
	}

	away := t.TempDir()
	withClaude(t, away)
	must(t, away, "git clone -q '"+origin+"' work/app")
	order := spawn.Order{Task: id, Harness: "claude", Prompt: "go", Dir: "app", Start: info.Start, Branch: "hatch/helper", Setup: "echo built >artifact"}
	m, store := machine(t, away, give(t, order, []byte(read(t, home, "out", "work.bundle"))), fstest.MapFS{"setup.state": {Data: []byte("ready\n")}}, true)
	start, err := m.Hold()
	if err != nil || start == nil {
		t.Fatalf("Hold: %v", err)
	}
	if v, err := store.Get(context.Background(), task.GetInput{ID: string(id)}); err != nil || v.State != task.Queued {
		t.Fatalf("a held task reads as %+v, %v", v, err)
	}
	if err := start(context.Background()); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(away, "work", "app")
	if read(t, work, "un tracked") != "new\n" || read(t, work, "unpushed") != "local\n" || !strings.HasPrefix(read(t, work, "list"), "ONE\n") {
		t.Error("the new machine lacks some of the work")
	}
	if _, err := os.Stat(filepath.Join(work, ".env")); err == nil {
		t.Error("a file git ignores was handed over")
	}
	if got := must(t, away, "cd work/app && git branch --show-current"); got != "hatch/helper\n" {
		t.Errorf("the agent works on %q", got)
	}

	must(t, away, `cd work/app && sed -i s/five/FIVE/ list && git commit -qam "agent's" && echo made >made && printf '\000\377' >binary`)
	must(t, away, spawn.Result("work/app", "out"))
	if stat := read(t, away, "out", "stat"); strings.Contains(stat, "artifact") || !strings.Contains(stat, "made") {
		t.Errorf("changes = %s; want the agent's and not the setup command's", stat)
	}
	must(t, home, "sed -i s/two/TWO/ work/app/list")
	copyFile(t, filepath.Join(away, "out", "result.bundle"), filepath.Join(home, "in", "result.bundle"))
	for range 2 {
		must(t, home, spawn.Apply(info.Top, "in/result.bundle", "helper", "in/conflicts"))
		app := filepath.Join(home, "work", "app")
		if got := read(t, app, "list"); got != "ONE\nTWO\nthree\nfour\nFIVE\n" {
			t.Errorf("list = %q; want both sides' changes", got)
		}
		if read(t, app, "made") != "made\n" || read(t, app, "binary") != "\x00\xff" || read(t, app, ".env") != "secret\n" {
			t.Error("a file is missing or changed after the merge")
		}
	}
	if got := read(t, home, "in", "conflicts"); got != "" {
		t.Errorf("conflicts = %q", got)
	}
	if got := must(t, home, "cd work/app && git log --oneline | wc -l"); strings.TrimSpace(got) != "2" {
		t.Errorf("the merge made commits: %s", got)
	}

	must(t, home, "sed -i s/FIVE/mine/ work/app/list")
	must(t, away, "cd work/app && sed -i s/FIVE/theirs/ list")
	must(t, away, spawn.Result("work/app", "out"))
	copyFile(t, filepath.Join(away, "out", "result.bundle"), filepath.Join(home, "in", "result.bundle"))
	must(t, home, spawn.Apply(info.Top, "in/result.bundle", "helper", "in/conflicts"))
	if got, list := read(t, home, "in", "conflicts"), read(t, home, "work", "app", "list"); got != "list\n" || !strings.Contains(list, "mine\n=======\ntheirs") {
		t.Errorf("conflicts = %q, list = %q", got, list)
	}
}

func TestARepositoryWithoutAnOriginIsHandedOverWhole(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			home, away := t.TempDir(), t.TempDir()
			withClaude(t, away)
			must(t, home, "git init -q --object-format="+format+" it\\'s && echo a >it\\'s/a && git -C it\\'s remote add origin /srv/git/its.git")
			must(t, home, spawn.Snapshot("~/it's", "out", "helper"))
			info, err := spawn.ParseInfo(read(t, home, "out", "info"))
			if err != nil || info.Origin != "" {
				t.Fatalf("info = %+v, %v", info, err)
			}
			m, _ := machine(t, away, give(t, spawn.Order{Task: id, Harness: "claude", Prompt: "go", Dir: "project", Start: info.Start, Branch: "hatch/helper"}, []byte(read(t, home, "out", "work.bundle"))), nil, false)
			start, err := m.Hold()
			if err != nil {
				t.Fatal(err)
			}
			if err := start(context.Background()); err != nil {
				t.Fatal(err)
			}
			if read(t, away, "work", "project", "a") != "a\n" {
				t.Error("the file didn't arrive")
			}
			if out, err := run(t, home, spawn.Snapshot("nowhere", "out", "helper")); err == nil || !strings.Contains(out, "nowhere isn't a git repository") {
				t.Errorf("a missing directory: %v %s", err, out)
			}
		})
	}
}

func TestATaskWhoseMachineCannotGetReadyFailsWithTheReason(t *testing.T) {
	for name, tc := range map[string]struct {
		order  spawn.Order
		state  fstest.MapFS
		clones bool
		want   string
	}{
		"clone":   {spawn.Order{}, fstest.MapFS{"setup.state": {Data: []byte("clone-failed\n")}}, true, "cloning the repository failed"},
		"setup":   {spawn.Order{Setup: "echo no such package; false"}, nil, false, "no such package"},
		"install": {spawn.Order{}, fstest.MapFS{"remote-control-codex.state": {Data: []byte("install-failed\n")}}, false, "codex couldn't be installed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", "/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin")
			tc.order.Task, tc.order.Harness, tc.order.Prompt = id, "codex", "go"
			m, store := machine(t, t.TempDir(), give(t, tc.order, nil), tc.state, tc.clones)
			start, err := m.Hold()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := start(ctx); err == nil {
				t.Error("start reported no error")
			}
			v, err := store.Get(ctx, task.GetInput{ID: string(id)})
			if err != nil || v.State != task.Failed || !strings.Contains(v.Error, tc.want) {
				t.Errorf("task = %+v, %v; want it failed with %q", v, err, tc.want)
			}
			if again, err := m.Hold(); again != nil || err != nil {
				t.Errorf("a restart holds a task that already ended: %v", err)
			}
		})
	}
}

func TestAMachineWithoutAnOrderDoesNothing(t *testing.T) {
	m, _ := machine(t, t.TempDir(), t.TempDir(), nil, false)
	if start, err := m.Hold(); start != nil || err != nil {
		t.Errorf("Hold = %v, want nothing", err)
	}
}

func TestAnEditGitCouldMistakeForNoChangeIsHandedOver(t *testing.T) {
	home := t.TempDir()
	must(t, home, "git init -q app && cd app && git config core.checkStat minimal && git config core.trustctime false && echo one >f && touch -d @1700000000 f && git add f && echo ONE >f && touch -d @1700000000 f .git/index")
	must(t, home, spawn.Snapshot("app", "out", "helper"))
	if got := must(t, home, "git -C app show refs/hatch/helper:f"); got != "ONE\n" {
		t.Errorf("handed over %q, want the edit", got)
	}
}

func handed(t *testing.T, home string, info spawn.Info, setup string) (away string) {
	t.Helper()
	away = t.TempDir()
	withClaude(t, away)
	m, _ := machine(t, away, give(t, spawn.Order{Task: id, Harness: "claude", Prompt: "go", Dir: "app", Start: info.Start, Branch: "hatch/helper", Setup: setup}, []byte(read(t, home, "out", "work.bundle"))), nil, false)
	start, err := m.Hold()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := start(ctx); err != nil {
		t.Fatal(err)
	}
	return away
}

func local(t *testing.T, script string) (home string, info spawn.Info) {
	t.Helper()
	home = t.TempDir()
	must(t, home, "git init -q -b main work/app && cd work/app && "+script)
	must(t, home, spawn.Snapshot("work/app", "out", "helper"))
	info, err := spawn.ParseInfo(read(t, home, "out", "info"))
	if err != nil {
		t.Fatal(err)
	}
	return home, info
}

func collect(t *testing.T, away, home string, info spawn.Info) string {
	t.Helper()
	must(t, away, spawn.Result("work/app", "out"))
	copyFile(t, filepath.Join(away, "out", "result.bundle"), filepath.Join(home, "in", "result.bundle"))
	must(t, home, spawn.Apply(info.Top, "in/result.bundle", "helper", "in/conflicts"))
	return read(t, home, "in", "conflicts")
}

func TestWorkGitCannotReadIsAnErrorNotAnEmptyChange(t *testing.T) {
	home, info := local(t, "echo a >a && git add a && git commit -qm first")
	away := handed(t, home, info, "")
	for _, dir := range []string{home, away} {
		must(t, dir, "cd work/app && echo edited >a && git init -q nested")
	}
	if out, err := run(t, home, spawn.Snapshot("work/app", "out", "helper")); err == nil {
		t.Errorf("the hand-over left out work without an error: %s", out)
	}
	if out, err := run(t, away, spawn.Result("work/app", "out")); err == nil {
		t.Errorf("the result left out work without an error: %s", out)
	}
}

func TestTheMergeIgnoresTheUsersDiffSettings(t *testing.T) {
	home, info := local(t, `echo '*.enc diff=up' >.gitattributes && printf 'one\ntwo\n' >list && git add -A && git commit -qm first &&
		git config diff.up.textconv 'tr a-z A-Z <' && git config diff.noprefix true && git config color.ui always && git config diff.external false && git config diff.context 0 && git config diff.orderFile missing`)
	away := handed(t, home, info, "")
	must(t, away, "cd work/app && mkdir d && echo cipher >d/s.enc && sed -i s/two/TWO/ list")
	if got := collect(t, away, home, info); got != "" {
		t.Errorf("conflicts = %q", got)
	}
	if got := read(t, home, "work", "app", "d", "s.enc"); got != "cipher\n" {
		t.Errorf("s.enc = %q", got)
	}
}

func TestSetupMayLeaveAServerRunningAndCommit(t *testing.T) {
	home, info := local(t, "echo a >a && git add a && git commit -qm first")
	away := handed(t, home, info, "sleep 12 & git config user.name s; git config user.email s@s; echo gen >gen && git add gen && git commit -qm generated")
	must(t, away, "cd work/app && echo b >b")
	if got := collect(t, away, home, info); got != "" || read(t, home, "work", "app", "b") != "b\n" {
		t.Errorf("conflicts = %q", got)
	}
}

func TestCollectingAgainAfterAFollowUpMergesOnlyWhatIsNew(t *testing.T) {
	home, info := local(t, "echo v0 >a && git add a && git commit -qm first")
	away := handed(t, home, info, "")
	for _, v := range []string{"v1", "v2"} {
		must(t, away, "cd work/app && echo "+v+" | tee a >made")
		if got := collect(t, away, home, info); got != "" {
			t.Errorf("%s conflicts in %q", v, got)
		}
		if a, made := read(t, home, "work", "app", "a"), read(t, home, "work", "app", "made"); a != v+"\n" || made != v+"\n" {
			t.Errorf("after %s: a = %q, made = %q", v, a, made)
		}
	}
	must(t, home, "cd work/app && git checkout -q -- a && rm made")
	if got := collect(t, away, home, info); got != "" || read(t, home, "work", "app", "made") != "v2\n" {
		t.Errorf("work the user discarded can't be collected again: %q", got)
	}
}

func TestACommitOnADeletedRemoteBranchIsFetchedByItsHash(t *testing.T) {
	home, origin := parent(t)
	must(t, home, "git -C '"+origin+"' config uploadpack.allowAnySHA1InWant true; cd work/app && git remote set-url origin '"+origin+"' && git checkout -q -b gone && echo g >g && git add g && git commit -qm g && git push -q origin gone && git -C '"+origin+"' branch -D gone && git remote set-url origin https://example.com/o/app.git && echo more >more")
	must(t, home, spawn.Snapshot("work/app", "out", "helper"))
	info, err := spawn.ParseInfo(read(t, home, "out", "info"))
	if err != nil {
		t.Fatal(err)
	}
	away := t.TempDir()
	withClaude(t, away)
	must(t, away, "git clone -q 'file://"+origin+"' work/app")
	m, _ := machine(t, away, give(t, spawn.Order{Task: id, Harness: "claude", Prompt: "go", Dir: "app", Start: info.Start, Branch: "hatch/helper"}, []byte(read(t, home, "out", "work.bundle"))), nil, false)
	start, err := m.Hold()
	if err != nil {
		t.Fatal(err)
	}
	if err := start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if read(t, away, "work", "app", "g") != "g\n" || read(t, away, "work", "app", "more") != "more\n" {
		t.Error("the new machine lacks some of the work")
	}
}

func TestUnpushedSubmoduleWorkIsRefused(t *testing.T) {
	home := t.TempDir()
	must(t, home, "git init -q lib && cd lib && echo l >l && git add l && git commit -qm l && cd .. && git init -q app && cd app && git -c protocol.file.allow=always submodule --quiet add \"$HOME/lib\" lib && git commit -qm first")
	must(t, home, spawn.Snapshot("app", "out", "helper"))
	must(t, home, "echo edit >app/lib/l")
	if out, err := run(t, home, spawn.Snapshot("app", "out", "helper")); err == nil || !strings.Contains(out, "submodule lib has changes") {
		t.Errorf("an edit in a submodule: %v %s", err, out)
	}
}

func TestARestartNeverPreparesATaskThatHadAFollowUp(t *testing.T) {
	home := t.TempDir()
	withClaude(t, home)
	m, store := machine(t, home, give(t, spawn.Order{Task: id, Harness: "claude", Prompt: "go"}, nil), nil, false)
	if start, err := m.Hold(); err != nil || start == nil {
		t.Fatal(err)
	}
	dir := filepath.Join(store.Dir, string(id))
	must(t, home, "sed -i 's/\"turns\": *1/\"turns\":2/' '"+dir+"/task.json' && grep -q '\"turns\":2' '"+dir+"/task.json'")
	if start, err := m.Hold(); start != nil || err != nil {
		t.Errorf("a queued follow-up was taken for a task that never ran: %v", err)
	}
}

func TestNoMaintenanceRunsBesideTheMerge(t *testing.T) {
	home, info := local(t, "echo a >a && git add a && git commit -qm first")
	away := handed(t, home, info, "")
	must(t, away, "cd work/app && echo b >b")
	must(t, away, spawn.Result("work/app", "out"))
	copyFile(t, filepath.Join(away, "out", "result.bundle"), filepath.Join(home, "in", "result.bundle"))
	if trace := must(t, home, "unset GIT_CONFIG_COUNT\nexport GIT_TRACE=1\n"+spawn.Apply(info.Top, "in/result.bundle", "helper", "in/conflicts")); !strings.Contains(trace, "fetch") || strings.Contains(trace, "maintenance run") {
		t.Errorf("git repacks the repository while the merge writes to it: %s", trace)
	}
}

func TestAFirstTaskWithoutHandedOverWorkStartsOnItsBranch(t *testing.T) {
	for branch, want := range map[string]string{"there": "there theirs", "new": "new main"} {
		t.Run(branch, func(t *testing.T) {
			home := t.TempDir()
			withClaude(t, home)
			must(t, home, "git init -q -b main origin && cd origin && git commit -q --allow-empty -m main && git checkout -q -b there && git commit -q --allow-empty -m theirs && git checkout -q main && git clone -q . ../work/app")
			m, _ := machine(t, home, give(t, spawn.Order{Task: task.NewID(), Harness: "claude", Prompt: "go", Dir: "app", Branch: branch}, nil), nil, false)
			start, err := m.Hold()
			if err != nil || start == nil {
				t.Fatalf("the machine found no order: %v", err)
			}
			if err := start(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(must(t, home, "cd work/app && echo $(git branch --show-current) $(git log -1 --format=%s)")); got != want {
				t.Errorf("the task starts on %q, want %q", got, want)
			}
		})
	}
}
