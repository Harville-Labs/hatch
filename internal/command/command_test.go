package command_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/command"
)

func newClient(t *testing.T) (*command.Client, string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return serve(t, home), home
}

// serve starts a new command server on home, as a restarted workspace does.
func serve(t *testing.T, home string) *command.Client {
	t.Helper()
	srv := httptest.NewServer(command.Handler(&command.Runner{
		Home:  home,
		Dir:   filepath.Join(home, ".commands"),
		Shell: func(args []string) *exec.Cmd { return exec.Command(args[0], args[1:]...) },
	}))
	t.Cleanup(srv.Close)
	return &command.Client{HTTP: srv.Client(), Base: srv.URL}
}

func refusedWith(err error, status int, words string) bool {
	var refused *command.Error
	return errors.As(err, &refused) && refused.Status == status && strings.Contains(refused.Message, words)
}

func seconds(n int) *int { return &n }

func TestACommandAnswersItsOutputAndExitCode(t *testing.T) {
	c, home := newClient(t)
	if err := os.Mkdir(filepath.Join(home, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		in     command.RunInput
		code   int
		output string
	}{
		{command.RunInput{Command: "echo out; echo err >&2; exit 3"}, 3, "out\nerr\n"},
		{command.RunInput{Command: "basename $PWD", Directory: "work"}, 0, "work\n"},
		{command.RunInput{Command: "basename $PWD", Directory: "~/work"}, 0, "work\n"},
		{command.RunInput{Command: "cat"}, 0, ""},
		{command.RunInput{Command: "kill -9 $$"}, 137, ""},
		{command.RunInput{Command: "sleep 30 & echo started"}, 0, "started\n"},
	} {
		v, err := c.Run(context.Background(), tt.in)
		if err != nil || v.State != command.Exited || v.ExitCode == nil || *v.ExitCode != tt.code || v.Output != tt.output {
			t.Errorf("%q = %+v, %v; want exit %d and %q", tt.in.Command, v, err, tt.code, tt.output)
		}
	}
}

func TestALongOutputKeepsItsStartAndEnd(t *testing.T) {
	c, _ := newClient(t)
	v, err := c.Run(context.Background(), command.RunInput{Command: "echo first; head -c 100000 /dev/zero | tr '\\0' x; echo last"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v.Output, "first\n") || !strings.HasSuffix(v.Output, "last\n") || v.Omitted == 0 || len(v.Output) > 40_100 {
		t.Fatalf("output has %d bytes, %d omitted; want its start and end only", len(v.Output), v.Omitted)
	}
	whole, err := os.ReadFile(v.OutputFile)
	if err != nil || len(whole) != 100000+len("first\nlast\n") {
		t.Fatalf("%s holds %d bytes, %v; want the whole output", v.OutputFile, len(whole), err)
	}
}

func TestACommandInTheBackgroundIsFollowedAndStoppedWithItsChildren(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	v, err := c.Run(ctx, command.RunInput{Command: "echo up; (sleep 2; touch survived) & wait", Wait: seconds(0)})
	if err != nil || v.State != command.Running || v.ExitCode != nil {
		t.Fatalf("Run with no wait = %+v, %v; want it running", v, err)
	}
	if v, err = c.Stop(ctx, v.ID); err != nil || v.State != command.Stopped || v.ExitCode != nil {
		t.Fatalf("Stop = %+v, %v; want it stopped", v, err)
	}
	if again, err := c.Get(ctx, v.ID, 0); err != nil || again.State != command.Stopped || again.Output != v.Output {
		t.Fatalf("Get = %+v, %v; want it still stopped", again, err)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(home, "survived")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a child outlived the stopped command: %v", err)
	}
}

func TestACommandIsKilledAtItsTimeout(t *testing.T) {
	c, _ := newClient(t)
	v, err := c.Run(context.Background(), command.RunInput{Command: "sleep 30", Timeout: "100ms"})
	if err != nil || v.State != command.TimedOut {
		t.Fatalf("Run = %+v, %v; want it timed out", v, err)
	}
}

func TestBadInputAndUnknownCommandsAreRefused(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	for _, in := range []command.RunInput{
		{},
		{Command: "true", Timeout: "soon"},
		{Command: "true", Timeout: "25h"},
		{Command: "true", Directory: "missing"},
		{Command: strings.Repeat("x", command.MaxCommand+1)},
	} {
		var refused *command.Error
		if _, err := c.Run(ctx, in); !errors.As(err, &refused) || refused.Status != 400 {
			t.Errorf("Run(%.40v) = %v, want a refusal", in, err)
		}
	}
	var refused *command.Error
	if _, err := c.Get(ctx, "cnothing", 0); !errors.As(err, &refused) || refused.Status != 404 {
		t.Errorf("Get of an unknown command = %v, want 404", err)
	}
}

func TestFilesAreWrittenAppendedAndReadInParts(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	if _, err := c.Write(ctx, command.WriteInput{Path: "work/new/run.sh", Content: "héllo ", Executable: true}); err != nil {
		t.Fatal(err)
	}
	w, err := c.Write(ctx, command.WriteInput{Path: "~/work/new/run.sh", Content: "world", Append: true})
	path := filepath.Join(home, "work/new/run.sh")
	if err != nil || w.Path != path || w.Size != 12 {
		t.Fatalf("append = %+v, %v", w, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, %v; want it executable", info.Mode(), err)
	}
	first, err := c.Read(ctx, command.ReadInput{Path: path, Limit: 2})
	if err != nil || first.Content != "h" || first.Encoding != "utf-8" || first.NextOffset != 1 || first.Size != 12 {
		t.Fatalf("a read that ends inside é = %+v, %v; want it to stop before é", first, err)
	}
	rest, err := c.Read(ctx, command.ReadInput{Path: path, Offset: first.NextOffset})
	if err != nil || rest.Content != "éllo world" || rest.NextOffset != 0 {
		t.Fatalf("the rest = %+v, %v", rest, err)
	}
}

func TestABinaryFileTravelsAsBase64AndALinkKeepsItsTarget(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	data := base64.StdEncoding.EncodeToString([]byte{0, 255, 1})
	if err := os.Symlink("real", filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "real"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(ctx, command.WriteInput{Path: "link", Content: data, Encoding: "base64"}); err != nil {
		t.Fatal(err)
	}
	got, err := c.Read(ctx, command.ReadInput{Path: "real"})
	if err != nil || got.Encoding != "base64" || got.Content != data {
		t.Fatalf("Read = %+v, %v; want the bytes in base64", got, err)
	}
	if info, err := os.Lstat(filepath.Join(home, "link")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the write replaced the link: %v, %v", info, err)
	}
}

func TestReadAndWriteRefuseWhatIsNoFile(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	for path, status := range map[string]int{home: 400, "/dev/zero": 400, "missing": 404, "": 400} {
		var refused *command.Error
		if _, err := c.Read(ctx, command.ReadInput{Path: path}); !errors.As(err, &refused) || refused.Status != status {
			t.Errorf("Read(%q) = %v, want status %d", path, err, status)
		}
	}
	var refused *command.Error
	if _, err := c.Write(ctx, command.WriteInput{Path: home, Content: "x"}); !errors.As(err, &refused) || refused.Status != 400 {
		t.Errorf("Write to a directory = %v, want a refusal", err)
	}
}

func alive(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err == nil {
		return !strings.Contains(string(stat), ") Z ")
	}
	if _, err := os.Stat("/proc/self"); err == nil {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func TestStopAndTimeoutReachProcessesTheCommandLeftBehind(t *testing.T) {
	t.Parallel()
	const stubborn = `(trap "" TERM; sh -c 'echo $PPID' >pid; while :; do sleep 0.1; done) & while [ ! -s pid ]; do sleep 0.01; done; `
	for name, tt := range map[string]struct {
		in    command.RunInput
		stop  bool
		state command.State
	}{
		"stop, with a child that ignores SIGTERM":    {command.RunInput{Command: stubborn + "wait", Wait: seconds(0)}, true, command.Stopped},
		"stop, after the command exited":             {command.RunInput{Command: stubborn + "exit 0"}, true, command.Exited},
		"timeout, with a child that ignores SIGTERM": {command.RunInput{Command: stubborn + "wait", Timeout: "1s"}, false, command.TimedOut},
		"timeout, after the command exited":          {command.RunInput{Command: stubborn + "exit 0", Timeout: "1s"}, false, command.Exited},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, home := newClient(t)
			v, err := c.Run(context.Background(), tt.in)
			if err != nil {
				t.Fatal(err)
			}
			var pid []byte
			for deadline := time.Now().Add(5 * time.Second); len(pid) == 0; time.Sleep(10 * time.Millisecond) {
				if pid, _ = os.ReadFile(filepath.Join(home, "pid")); time.Now().After(deadline) {
					t.Fatal("the child never started")
				}
			}
			if tt.stop {
				if v, err = c.Stop(context.Background(), v.ID); err != nil {
					t.Fatal(err)
				}
			}
			for deadline := time.Now().Add(9 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				n, err := strconv.Atoi(strings.TrimSpace(string(pid)))
				if err != nil {
					t.Fatal(err)
				}
				if !alive(n) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("child %s is still alive", pid)
				}
			}
			if v, err = c.Get(context.Background(), v.ID, 0); err != nil || v.State != tt.state {
				t.Errorf("state = %s, %v; want %s", v.State, err, tt.state)
			}
		})
	}
}
