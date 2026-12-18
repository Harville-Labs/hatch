package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Harville-Labs/hatch/crew/harness"
)

// Runner runs one turn of a task: what `crew run-task` does. Home is where
// it looks for a CLI that isn't on PATH, in the directories its installer
// uses.
type Runner struct {
	Dir  string
	Home string
}

// Run runs the task's latest turn: it waits for the work directory, clones
// or checks out the repo, runs the agent with the prompt on stdin, and
// records how the turn ended. A cancelled task is left as it is.
func (r Runner) Run(ctx context.Context, id ID) error {
	dir := filepath.Join(r.Dir, string(id))
	var m meta
	data, err := os.ReadFile(filepath.Join(dir, metaFile))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	prompt, err := os.ReadFile(filepath.Join(dir, promptFile(m.Turns)))
	if err != nil {
		return r.fail(dir, m.Turns, Queued, "the task's prompt is missing")
	}
	_ = os.Remove(filepath.Join(dir, promptFile(m.Turns)))
	if err := writeFile(dir, pidFile, []byte(strconv.Itoa(os.Getpid()))); err != nil {
		return err
	}
	work, err := lockWork(r.Dir, m.Dir)
	if err != nil {
		return r.fail(dir, m.Turns, Queued, "couldn't wait for the work directory: "+err.Error())
	}
	defer work.Close()
	if ok, err := transition(dir, Running, Queued); err != nil || !ok {
		return err
	}
	if m.Repo != "" {
		if err := checkout(ctx, m, filepath.Join(dir, errFile(m.Turns))); err != nil {
			return r.fail(dir, m.Turns, Running, err.Error())
		}
	}
	h, err := harness.Named(m.Harness)
	if err != nil {
		return r.fail(dir, m.Turns, Running, err.Error())
	}
	cli, err := Find(h, r.Home)
	if err != nil {
		return r.fail(dir, m.Turns, Running, err.Error())
	}
	session := ""
	if m.Turns > 1 {
		session = Session(h, dir, m.Turns-1)
	}
	code, err := r.agent(ctx, dir, m, cli, h.Args(session), prompt)
	if err != nil {
		return r.fail(dir, m.Turns, Running, fmt.Sprintf("couldn't run %s: %v", h.CLI, err))
	}
	_ = writeFile(dir, exitFile(m.Turns), []byte(strconv.Itoa(code)))
	turn := ReadTurn(h, readRange(filepath.Join(dir, outFile(m.Turns)), readTail, true))
	end := Succeeded
	if code != 0 || turn.Error != "" || !turn.Done {
		end = Failed
	}
	_, err = transition(dir, end, Running)
	return err
}

func (r Runner) agent(ctx context.Context, dir string, m meta, cli string, args []string, prompt []byte) (int, error) {
	out, err := os.OpenFile(filepath.Join(dir, outFile(m.Turns)), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	stderr, err := os.OpenFile(filepath.Join(dir, errFile(m.Turns)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer stderr.Close()
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir = m.Dir
	cmd.Stdin = bytes.NewReader(prompt)
	cmd.Stdout = &cappedWriter{w: out, limit: maxOut}
	cmd.Stderr = &cappedWriter{w: stderr, limit: maxErr}
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}

func (r Runner) fail(dir string, turn int, from State, reason string) error {
	_ = writeFile(dir, failFile(turn), []byte(reason))
	_, err := transition(dir, Failed, from)
	return err
}

// Find locates h's CLI on PATH, or else where its installer puts it under
// home.
func Find(h harness.Harness, home string) (string, error) {
	if path, err := exec.LookPath(h.CLI); err == nil {
		return path, nil
	}
	for _, bin := range h.Bins {
		path := filepath.Join(home, bin, h.CLI)
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s isn't installed on this machine: install it with `curl -fsSL %s | bash`, sign in with `crew login %s`, and check with `crew doctor`", h.CLI, h.Installer, h.Name)
}

// checkout clones the task's repo into its directory, or reuses a clone of
// the same repo there, and checks out its branch, creating it when it
// doesn't exist. git never prompts: a repo that needs credentials it lacks
// fails.
func checkout(ctx context.Context, m meta, log string) error {
	stderr, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer stderr.Close()
	git := func(dir string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
		cmd.Stderr = &cappedWriter{w: stderr, limit: maxErr}
		return cmd.Output()
	}
	if _, err := os.Stat(m.Dir); errors.Is(err, os.ErrNotExist) {
		if _, err := git(filepath.Dir(m.Dir), "clone", "--", m.Repo, m.Dir); err != nil {
			return fmt.Errorf("git clone %s failed; its error is in the task's progress log: %w", m.Repo, err)
		}
	} else {
		origin, err := git(m.Dir, "remote", "get-url", "origin")
		if err != nil || strings.TrimSpace(string(origin)) != m.Repo {
			return fmt.Errorf("%s already exists and isn't a clone of %s; move it away or use that repo's URL", m.Dir, m.Repo)
		}
		if _, err := git(m.Dir, "fetch", "--quiet", "origin"); err != nil {
			return fmt.Errorf("git fetch in %s failed: %w", m.Dir, err)
		}
	}
	if m.Branch == "" {
		return nil
	}
	if _, err := git(m.Dir, "checkout", m.Branch, "--"); err == nil {
		return nil
	}
	if _, err := git(m.Dir, "checkout", "-b", m.Branch); err != nil {
		return fmt.Errorf("couldn't check out or create branch %s: %w", m.Branch, err)
	}
	return nil
}
