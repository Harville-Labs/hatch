package task

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCheckoutClonesThenReusesTheCloneAndTracksOrCreatesTheBranch(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	git(t, root, "init", "-q", "-b", "main", origin)
	git(t, origin, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, origin, "branch", "feature")
	m := meta{Repo: origin, Dir: filepath.Join(root, "work", "origin"), Branch: "feature"}
	if err := os.MkdirAll(filepath.Dir(m.Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(root, "err.log")
	if err := checkout(context.Background(), m, log); err != nil {
		t.Fatal(err)
	}
	if got := git(t, m.Dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature" {
		t.Errorf("checked out %q, want the remote's feature branch", got)
	}
	git(t, m.Dir, "commit", "-q", "--allow-empty", "-m", "an earlier task's")
	m.Branch = "crew/new"
	if err := checkout(context.Background(), m, log); err != nil {
		t.Fatal(err)
	}
	if got := git(t, m.Dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "crew/new" {
		t.Errorf("checked out %q, want a new branch", got)
	}
	if got := git(t, m.Dir, "log", "--format=%s"); got != "first" {
		t.Errorf("a new branch starts with %q, want only the default branch's commits", got)
	}
	m.Repo = filepath.Join(root, "other")
	if err := checkout(context.Background(), m, log); err == nil || !strings.Contains(err.Error(), "isn't a clone of") {
		t.Errorf("reusing a clone of another repo: %v", err)
	}
}
