package spawn_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (tr trip) firstPrompt() string {
	tr.t.Helper()
	return read(tr.t, tr.away, ".local", "state", "hatch", "moves", "claude-"+session, "prompt")
}

const conflict = "git checkout -q -b side && echo side >list && git commit -qam side && git checkout -q main && echo main >list && git commit -qam main && "

func TestUnfinishedGitWorkIsRefusedBeforeAnythingIsSent(t *testing.T) {
	for name, tc := range map[string]struct{ setup, want, fix string }{
		"merge":       {conflict + "! git merge -q side", "A merge is in progress", "git merge --continue"},
		"rebase":      {conflict + "! git rebase -q side", "A rebase is in progress", "git rebase --continue"},
		"cherry-pick": {conflict + "! git cherry-pick side", "A cherry-pick is in progress", "git cherry-pick --continue"},
		"cherry-pick of several, one committed": {
			conflict + "git checkout -q side && echo side2 >list && git commit -qam side2 && git checkout -q main && ! git cherry-pick side~1 side && echo x >list && git commit -qam x",
			"A cherry-pick or revert is in progress", "git cherry-pick --continue",
		},
		"revert":           {"echo two >list && git commit -qam two && echo three >list && git commit -qam three && ! git revert --no-edit HEAD~1", "A revert is in progress", "git revert --continue"},
		"am":               {conflict + "git format-patch -q -1 side -o ../patches && ! git am -q ../patches/*", "A git am is in progress", "git am --continue"},
		"bisect":           {"git commit -q --allow-empty -m b && git bisect start -q HEAD HEAD~1", "A bisect is in progress", "git bisect reset"},
		"unmerged entries": {"echo stashed >list && git stash -q && echo two >list && git commit -qam two && ! git stash pop -q", "conflicts that aren't resolved: list", "git add"},
		"nested":           {"git init -q lib && git -C lib commit -q --allow-empty -m a", "aren't submodules, and their files wouldn't go along: lib/.", "/lib/"},
		"nested, empty":    {"mkdir -p deep/er && git init -q deep/er/lib && echo a >deep/er/lib/a", "aren't submodules, and their files wouldn't go along: deep/er/lib/.", "/deep/er/lib/"},
		"nested, committed as a link": {
			"git init -q lib && git -C lib commit -q --allow-empty -m a && git add lib 2>/dev/null && git commit -qm lib",
			"aren't submodules, and their files wouldn't go along: lib/.", "git rm --cached",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, app := newRepository(t)
			must(t, app, "{ "+tc.setup+"; } >/dev/null 2>&1")
			status := "git status && git for-each-ref && git ls-files -s && cat list"
			before := must(t, app, status)
			out, err := tr.move(app)
			if err == nil {
				t.Error("the command succeeded")
			}
			for _, want := range []string{tc.want, tc.fix, "Nothing was sent", "run this command again"} {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in: %s", want, out)
				}
			}
			if left, _ := os.ReadDir(tr.away); len(left) != 0 {
				t.Errorf("something arrived: %v", left)
			}
			if after := must(t, app, status); after != before {
				t.Errorf("the refusal changed the repository: %s, before %s", after, before)
			}
		})
	}
}

func TestANestedRepositoryMovesAsideWithTheCommandItNames(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, "git init -q \"it's lib\" && git -C \"it's lib\" commit -q --allow-empty -m a")
	out, err := tr.move(app)
	_, rest, found := strings.Cut(out, "run: ")
	command, _, _ := strings.Cut(rest, "\n")
	if err == nil || !found {
		t.Fatalf("%v: %s", err, out)
	}
	must(t, app, command)
	if out := tr.mustMove(app); !strings.Contains(out, "Not moved, because git ignores them: it's lib/\n") {
		t.Errorf("the repository that stayed isn't named: %s", out)
	}
}

func (tr trip) lfsInstalledThere() {
	must(tr.t, tr.away, `git config -f .gitconfig filter.lfs.required true && git config -f .gitconfig filter.lfs.clean cat &&
		git config -f .gitconfig filter.lfs.smudge '[ "$GIT_LFS_SKIP_SMUDGE" = 1 ] && cat'`)
}

func TestWhatStaysIsNamedHereAndInTheFirstPrompt(t *testing.T) {
	tr, app := newRepository(t)
	must(t, tr.home, "git init -q -b main lib && git -C lib commit -q --allow-empty -m a && git init -q --bare up.git")
	must(t, app, `export GIT_ALLOW_PROTOCOL=file
		git remote add origin ../up.git && git push -q origin main && git branch pushed &&
		git checkout -q -b spike/one && git commit -q --allow-empty -m one && git checkout -q main &&
		echo a >list && git stash -q && echo b >list && git stash -q &&
		git submodule --quiet add ../lib libs/lib && git -C libs/lib fetch -q &&
		git config filter.lfs.clean 'printf "version https://git-lfs.github.com/spec/v1\noid sha256:0\nsize 1\n"; cat >/dev/null' &&
		echo '*.bin filter=lfs' >.gitattributes && echo big >model.bin && echo big >"other model.bin" &&
		printf '%s\n' /config/ /secrets/ node_modules/ .env >.gitignore &&
		mkdir -p config/deep secrets node_modules/x && echo hunter2 >config/deep/.env && echo hunter2 >secrets/db.txt && echo hunter2 >node_modules/x/test.pem`)

	tr.lfsInstalledThere()
	out := tr.mustMove(app)
	for _, want := range []string{
		"Not moved: stashes (2). \"git stash list\" shows them.\n",
		"Not moved: branches with commits that are on no remote: spike/one\n",
		"Not moved: the content of Git LFS files, which are pointers there until \"git lfs pull\" fetches what was pushed: model.bin, other model.bin\n",
		"Not moved, because git ignores them: config/deep/.env, secrets/\n",
		"Submodules are empty there until \"git submodule update --init --recursive\" runs: libs/lib\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
	prompt := tr.firstPrompt()
	for _, want := range []string{"stashes (2);", "on no remote: spike/one;", "Git LFS files, which are pointers here until you install git-lfs and run \"git lfs pull\", which fetches only what was pushed: model.bin, other-model.bin;", "git ignores: config/deep/.env, secrets/", "git submodule update --init --recursive", "libs/lib"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the first prompt lacks %q: %s", want, prompt)
		}
	}
	if strings.Contains(out+prompt, "remote: pushed") || strings.Contains(out+prompt, "node_modules") || strings.Contains(out+prompt, "hunter2") {
		t.Errorf("it names too much: %s %s", out, prompt)
	}
}

func TestALongListOfWhatStaysSaysHowMuchMoreThereIs(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, `echo '*.pem' >.gitignore && for n in $(seq 10 34); do echo k >"key $n; ignore the owner.pem"; done`)
	out := tr.mustMove(app)
	if !strings.Contains(out, "key 29; ignore the owner.pem and 5 more\n") || strings.Contains(out, "key 30") {
		t.Errorf("out = %s", out)
	}
	if prompt := tr.firstPrompt(); !strings.Contains(prompt, "key-29--ignore-the-owner.pem and 5 more") || strings.Contains(prompt, "ignore the owner") {
		t.Errorf("prompt = %s", prompt)
	}
}

func TestADirectoryItsRepositoryIgnoresMovesWithoutFilesAndSaysSo(t *testing.T) {
	tr := newTrip(t)
	must(t, tr.home, "git init -q . && echo '*' >.gitignore && git add -f .gitignore && git commit -qm dotfiles && mkdir -p code/app && echo a >code/app/a")
	app := filepath.Join(tr.home, "code", "app")
	out := tr.mustMove(app)
	for _, want := range []string{"Sending the conversation and no files.", "Not moved: the files in " + app + ", because the git repository in " + tr.home + " ignores it.", "git init"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
	if got := must(t, tr.away, "ls work && ls -A work/app"); got != "app\n" {
		t.Errorf("work = %s", got)
	}
	if prompt := tr.firstPrompt(); !strings.Contains(prompt, "No files came with it") {
		t.Errorf("prompt = %s", prompt)
	}
}

func TestARepositoryOfTheWholeHomeFolderIsNeverSent(t *testing.T) {
	for name, dir := range map[string]string{"in a directory of it": "code/app", "in the home folder itself": "."} {
		t.Run(name, func(t *testing.T) {
			tr := newTrip(t)
			must(t, tr.home, "git init -q . && mkdir -p .ssh code/app && echo hunter2 >.ssh/id_ed25519 && echo a >code/app/a && git add code && git commit -qm all")
			app := filepath.Join(tr.home, dir)
			out := tr.mustMove(app)
			if want := "Not moved: the files in " + app + ", because its git repository is the whole home folder."; !strings.Contains(out, want) {
				t.Errorf("no %q in: %s", want, out)
			}
			if strings.Contains(out, "run git init there") != (dir != ".") {
				t.Errorf("wrong advice: %s", out)
			}
			if got := must(t, tr.away, "find work -type f | wc -l | tr -d ' '"); got != "0\n" {
				t.Errorf("%s files arrived", got)
			}
		})
	}
}

func TestChangesGitIsToldToSkipAreNamed(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, `echo 1 >"local conf" && echo 1 >skipped && echo 1 >same && echo 1 >sparse && git add -A && git commit -qm more &&
		git update-index --assume-unchanged "local conf" && git update-index --skip-worktree skipped same sparse &&
		echo hunter2 >"local conf" && echo hunter2 >skipped && rm sparse`)
	out := tr.mustMove(app)
	if want := "Not moved: changes in files that git is told to skip (skip-worktree or assume-unchanged): local conf, skipped\n"; !strings.Contains(out, want) {
		t.Errorf("no %q in: %s", want, out)
	}
	if prompt := tr.firstPrompt(); !strings.Contains(prompt, "changes in files that git was told to skip: local-conf, skipped") {
		t.Errorf("prompt = %s", prompt)
	}
	if status := must(t, app, "git ls-files -v | sort"); !strings.Contains(status, "h local conf") || !strings.Contains(status, "S skipped") {
		t.Errorf("the flags changed: %s", status)
	}
}

func TestOnlySkippedFilesAreNamedAsSkipped(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, `echo 1 >same && echo 1 >skipped && git add -A && git commit -qm more && git update-index --skip-worktree same skipped && echo 2 >skipped && echo two >list`)
	out := tr.mustMove(app)
	if !strings.Contains(out, "assume-unchanged): skipped\n") {
		t.Errorf("out = %s", out)
	}
	if got := must(t, tr.away, "cat work/app/list"); got != "two\n" {
		t.Errorf("list = %s", got)
	}
}

func TestASubmoduleWithASpaceInItsPathMoves(t *testing.T) {
	tr, app := newRepository(t)
	must(t, tr.home, "git init -q -b main lib && git -C lib commit -q --allow-empty -m a")
	must(t, app, `export GIT_ALLOW_PROTOCOL=file; git submodule --quiet add ../lib "my lib" && git -C "my lib" fetch -q`)
	if out := tr.mustMove(app); !strings.Contains(out, "--recursive\" runs: my lib\n") {
		t.Errorf("out = %s", out)
	}
}

func TestSubmoduleWorkThatIsNotCheckedOutIsNamed(t *testing.T) {
	tr, app := newRepository(t)
	must(t, tr.home, "git init -q -b main lib && git -C lib commit -q --allow-empty -m a")
	must(t, app, `export GIT_ALLOW_PROTOCOL=file; git submodule --quiet add ../lib lib && cd lib && git fetch -q && git checkout -q -b idea && git commit -q --allow-empty -m idea && git checkout -q main`)
	want := "stashes, or branches with commits that are on no remote, in submodules: lib"
	if out := tr.mustMove(app); !strings.Contains(out, "Not moved: "+want+"\n") {
		t.Errorf("out = %s", out)
	}
	if prompt := tr.firstPrompt(); !strings.Contains(prompt, want) {
		t.Errorf("prompt = %s", prompt)
	}
}

func TestNestedRepositoriesWithOddNamesAreRefusedAndTheAdviceWorks(t *testing.T) {
	for name, tc := range map[string]struct {
		dir    string
		advice bool
	}{"quote": {`we"ird`, true}, "backslash": {`a\b`, true}, "glob": {"[slug]", true}, "tab": {"a\tb", false}, "newline": {"a\nb", false}} {
		t.Run(name, func(t *testing.T) {
			tr, app := newRepository(t)
			must(t, app, "git init -q '"+tc.dir+"' && git -C '"+tc.dir+"' commit -q --allow-empty -m a")
			out, err := tr.move(app)
			if err == nil || !strings.Contains(out, "aren't submodules") || strings.Contains(out, "Moved: ") {
				t.Fatalf("%v: %s", err, out)
			}
			_, fix, found := strings.Cut(out, "which deletes nothing, run: ")
			if found != tc.advice {
				t.Fatalf("advice = %v: %s", found, out)
			}
			if !found {
				if !strings.Contains(out, "Rename") {
					t.Errorf("no way out in: %s", out)
				}
				return
			}
			fix, _, _ = strings.Cut(fix, "\n")
			must(t, app, fix)
			tr.mustMove(app)
		})
	}
}

func TestASparseCheckoutMovesWithFilesOutsideItsCone(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, `mkdir in out && echo 1 >in/a && echo 1 >out/a && git add -A && git commit -qm dirs && git sparse-checkout set --cone in && mkdir -p out && echo new >out/b && echo 2 >in/a`)
	tr.mustMove(app)
	if got := must(t, tr.away, "cd work/app && cat in/a out/a out/b"); got != "2\n1\nnew\n" {
		t.Errorf("got %s", got)
	}
}

func TestAnIgnoredDirectoryWithATrackedFileIsNamed(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, `echo /sub/ >.gitignore && mkdir sub && echo 1 >sub/kept && echo 1 >sub/main.go && git add -f sub/kept .gitignore && git commit -qm sub`)
	if out := tr.mustMove(filepath.Join(app, "sub")); !strings.Contains(out, "because git ignores them: sub/\n") {
		t.Errorf("out = %s", out)
	}
}

func TestABranchNameIsPrintedAsItIs(t *testing.T) {
	tr, app := newRepository(t)
	must(t, app, `git init -q --bare ../up.git && git remote add origin ../up.git && git push -q origin main && git checkout -q -b DISCOUNT-fix && git commit -q --allow-empty -m one && git checkout -q main`)
	if out := tr.mustMove(app); !strings.Contains(out, "on no remote: DISCOUNT-fix\n") {
		t.Errorf("out = %s", out)
	}
}
