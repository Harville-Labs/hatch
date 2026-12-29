package command

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func runnerOn(t *testing.T, home string, full func(path string) bool) *Runner {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	return &Runner{
		Home:  home,
		Dir:   filepath.Join(home, "commands"),
		Shell: func(args []string) *exec.Cmd { return exec.Command(args[0], args[1:]...) },
		Log:   slog.New(slog.DiscardHandler),
		disk: &disk{
			replace: realDisk.replace,
			save: func(path string, data []byte) error {
				if full(path) {
					return syscall.ENOSPC
				}
				return realDisk.save(path, data)
			},
			create: func(path string) (*os.File, error) {
				if full(path) {
					return nil, syscall.ENOSPC
				}
				return realDisk.create(path)
			},
			write: realDisk.write,
		},
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s never happened", what)
		}
	}
}

func TestACommandOnAFullHomeVolumeRunsAndKeepsItsOutputElsewhere(t *testing.T) {
	home := t.TempDir()
	for name, full := range map[string]func(string) bool{
		"nothing fits": func(path string) bool { return strings.HasPrefix(path, home) },
		"no log fits":  func(path string) bool { return strings.HasPrefix(path, home) && strings.HasSuffix(path, ".log") },
	} {
		r := runnerOn(t, home, full)
		v, err := r.Run(context.Background(), RunInput{Command: "echo out; echo err >&2; exit 3", SeparateStderr: true})
		if err != nil || v.State != Exited || *v.ExitCode != 3 || v.Output != "out\n" || v.Stderr != "err\n" || !strings.Contains(v.Warning, "home volume") {
			t.Fatalf("%s: Run = %+v, %v; want it to run, with a warning", name, v, err)
		}
		if data, err := os.ReadFile(v.OutputFile); err != nil || string(data) != "out\n" || strings.HasPrefix(v.OutputFile, home) {
			t.Errorf("%s: %s holds %q, %v; want the output, outside the full volume", name, v.OutputFile, data, err)
		}
		if l, err := r.List(); err != nil || len(l.Commands) != 1 || l.Commands[0].ID != v.ID {
			t.Errorf("%s: List = %+v, %v", name, l, err)
		}
		if left, _ := os.ReadDir(r.Dir); len(left) != 0 {
			t.Errorf("%s: the full volume still got %v", name, left)
		}
	}
}

func TestACommandRunsWhenItsOutputCanBeKeptNowhere(t *testing.T) {
	ctx := context.Background()
	r := runnerOn(t, t.TempDir(), func(string) bool { return true })
	v, err := r.Run(ctx, RunInput{Command: "echo lost; echo kept >file; exit 3", SeparateStderr: true})
	if err != nil || v.State != Exited || *v.ExitCode != 3 || v.Output != "" || v.OutputFile != "" || !strings.Contains(v.Warning, "couldn't keep this command's output") {
		t.Fatalf("Run = %+v, %v; want it to run, and to say its output is lost", v, err)
	}
	if data, err := os.ReadFile(filepath.Join(r.Home, "file")); err != nil || string(data) != "kept\n" {
		t.Errorf("the command left %q, %v", data, err)
	}
	if v, err = r.Run(ctx, RunInput{Command: "read x; exit $x", Terminal: true, Wait: new(int)}); err != nil || v.State != Running {
		t.Fatalf("Run on a terminal = %+v, %v", v, err)
	}
	wait := 1
	if _, err = r.Type(ctx, v.ID, TypeInput{Input: "7", Enter: true, Wait: &wait}); err != nil {
		t.Fatal(err)
	}
	if v, err = r.Get(ctx, v.ID, 20); err != nil || v.State != Exited || *v.ExitCode != 7 {
		t.Errorf("Get = %+v, %v; want what it read", v, err)
	}
}

func TestAnEndThatCouldNotBeSavedIsSavedLater(t *testing.T) {
	ctx := context.Background()
	var full atomic.Bool
	r := runnerOn(t, t.TempDir(), func(string) bool { return full.Load() })
	var logged bytes.Buffer
	r.Log = slog.New(slog.NewTextHandler(&logged, nil))
	v, err := r.Run(ctx, RunInput{Command: "until [ -e go ]; do sleep 0.01; done; exit 3 # hunter2", Wait: new(int)})
	if err != nil {
		t.Fatal(err)
	}
	full.Store(true)
	if err := os.WriteFile(filepath.Join(r.Home, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err = r.Get(ctx, v.ID, 20); err != nil || v.State != Exited || !strings.Contains(v.Warning, "end of the output may be missing") {
		t.Fatalf("Get = %+v, %v; want a warning", v, err)
	}
	if text := logged.String(); !strings.Contains(text, "no space left") || strings.Contains(text, "hunter2") {
		t.Errorf("logged %q; want the cause without the command", text)
	}
	full.Store(false)
	if _, err = r.List(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "saving how it ended", func() bool {
		rec, err := r.store().read(v.ID)
		return err == nil && rec.State == Exited
	})
	again := &Runner{Home: r.Home, Dir: r.Dir}
	if v, err = again.Get(ctx, v.ID, 0); err != nil || v.State != Exited || *v.ExitCode != 3 || !strings.Contains(v.Warning, "may be missing") {
		t.Errorf("Get after a restart = %+v, %v; want how it ended, and the warning", v, err)
	}
}

func TestKeptOutputIsBoundedButNeverARunningOrTheLatestCommands(t *testing.T) {
	ctx := context.Background()
	r := runnerOn(t, t.TempDir(), func(string) bool { return false })
	r.maxOutput = 1000
	run := func(command string, wait int) string {
		t.Helper()
		v, err := r.Run(ctx, RunInput{Command: command, Wait: &wait})
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	const print = "printf %0600d 0"
	slow := run("until [ -e go ]; do sleep 0.01; done; printf %05000d 0", 0)
	running := run("printf %05000d 0; sleep 60", 0)
	t.Cleanup(func() { _, _ = r.Stop(ctx, running) })
	first, second := run(print, 20), run(print, 20)
	for range keptAnyway - 1 {
		run(print, 20)
	}
	kept := func(id string) bool {
		var err error
		eventually(t, "keeping the log exactly as long as the command", func() bool {
			_, err = r.Get(ctx, id, 0)
			_, statErr := os.Stat(filepath.Join(r.Dir, id+outputSuffix))
			return (err == nil) == (statErr == nil)
		})
		return err == nil
	}
	eventually(t, "dropping the oldest output", func() bool { return !kept(first) })
	if !kept(second) || !kept(running) || !kept(slow) {
		t.Error("the bound dropped one of the latest commands, or a running one")
	}
	if err := os.WriteFile(filepath.Join(r.Home, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "dropping what ended before", func() bool { return !kept(second) })
	if v, err := r.Get(ctx, slow, 0); err != nil || v.State != Exited || v.Output != strings.Repeat("0", 5000) {
		t.Errorf("the command that ended last = %+v, %v; want it kept though it started first and is over the bound", v, err)
	}
	if !kept(running) {
		t.Error("the bound dropped a running command's output")
	}
}
