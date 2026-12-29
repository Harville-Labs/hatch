package command_test

import (
	"context"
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

func TestStdinReachesTheCommandAndThenEnds(t *testing.T) {
	c, _ := newClient(t)
	big := strings.Repeat("0123456789abcde\n", 20<<10/16*10)
	for _, tt := range []struct{ command, stdin, output string }{
		{"cat; echo end", "one\ntwo\n", "one\ntwo\nend\n"},
		{"wc -c | tr -d ' '", big, strconv.Itoa(len(big)) + "\n"},
		{"echo ignored it", big, "ignored it\n"},
	} {
		v, err := c.Run(context.Background(), command.RunInput{Command: tt.command, Stdin: tt.stdin})
		if err != nil || v.State != command.Exited || v.Output != tt.output {
			t.Errorf("%q = %+v, %v; want %q", tt.command, v, err, tt.output)
		}
	}
}

func TestStderrComesApartWhenAsked(t *testing.T) {
	c, _ := newClient(t)
	v, err := c.Run(context.Background(), command.RunInput{Command: "echo out; echo err >&2", SeparateStderr: true})
	if err != nil || v.Output != "out\n" || v.Stderr != "err\n" {
		t.Fatalf("Run = %+v, %v; want each stream in its own field", v, err)
	}
	if data, err := os.ReadFile(v.StderrFile); err != nil || string(data) != "err\n" {
		t.Errorf("%s holds %q, %v", v.StderrFile, data, err)
	}
}

func TestInputsThatExcludeEachOtherAreRefused(t *testing.T) {
	c, _ := newClient(t)
	for words, in := range map[string]command.RunInput{
		"send_input":         {Command: "cat", Terminal: true, Stdin: "x"},
		"together":           {Command: "cat", Terminal: true, SeparateStderr: true},
		"regular expression": {Command: "cat", WaitFor: "("},
		"write_file":         {Command: "cat", Stdin: strings.Repeat("x", command.MaxContent+1)},
	} {
		if _, err := c.Run(context.Background(), in); !refusedWith(err, 400, words) {
			t.Errorf("Run with %s = %v", words, err)
		}
	}
}

func TestWaitForAnswersAsSoonAsTheOutputMatches(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	start := time.Now()
	v, err := c.Run(ctx, command.RunInput{Command: `printf 'http://localhost:\033[1m51'; sleep 0.3; printf '73\033[0m/'; sleep 30`, WaitFor: `localhost:5173/$`, Wait: seconds(20)})
	if err != nil || v.Matched == nil || !*v.Matched || v.State != command.Running || time.Since(start) > 10*time.Second {
		t.Fatalf("Run = %+v, %v after %s; want a match over two writes and a color", v, err, time.Since(start))
	}
	if _, err := c.Stop(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	for _, in := range []command.RunInput{{Command: "echo up", WaitFor: "never"}, {Command: "echo up; sleep 30", WaitFor: "never", Wait: seconds(0)}} {
		if v, err = c.Run(ctx, in); err != nil || v.Matched == nil || *v.Matched {
			t.Errorf("%q = %+v, %v; want matched false", in.Command, v, err)
		}
	}
}

func TestSinceAnswersOnlyNewOutput(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	v, err := c.Run(ctx, command.RunInput{Command: "echo one; sleep 0.5; echo two; sleep 0.5; echo ready; sleep 30", WaitFor: "one"})
	if err != nil || v.Output != "one\n" || v.NextOffset == nil {
		t.Fatalf("Run = %+v, %v", v, err)
	}
	if v, err = c.Follow(ctx, v.ID, command.Follow{Since: v.NextOffset, Wait: 20}); err != nil || v.Output != "two\n" || v.State != command.Running {
		t.Fatalf("Follow = %+v, %v; want only the new line, once there is one", v, err)
	}
	if v, err = c.Follow(ctx, v.ID, command.Follow{Since: v.NextOffset, Wait: 20, WaitFor: "one|ready"}); err != nil || v.Output != "ready\n" || !*v.Matched {
		t.Fatalf("Follow = %+v, %v; want a search from since", v, err)
	}
	far := int64(1000)
	if _, err := c.Follow(ctx, v.ID, command.Follow{Since: &far}); !refusedWith(err, 400, "past the end") {
		t.Errorf("Follow past the end = %v", err)
	}
	if v, err = c.Follow(ctx, v.ID, command.Follow{Since: v.NextOffset, Stop: true}); err != nil || v.State != command.Stopped || v.Output != "" {
		t.Errorf("Follow with stop = %+v, %v", v, err)
	}
}

func TestWaitForAnswersInTimeWhateverTheOutputHolds(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	v, err := c.Run(ctx, command.RunInput{Command: "sleep 60", Wait: seconds(0)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Stop(ctx, v.ID) })
	if err := os.Truncate(v.OutputFile, 64<<30); err != nil {
		t.Fatal(err)
	}
	within, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	v, err = c.Follow(within, v.ID, command.Follow{Wait: 1, WaitFor: "never"})
	if err != nil || v.Matched == nil || *v.Matched || !strings.Contains(v.Warning, "to search on") {
		t.Fatalf("Follow = matched %v, warning %q, %v; want matched false after a second, and where to go on", v.Matched, v.Warning, err)
	}
}

func TestStopWithAnInvalidInputStopsNothing(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	v, err := c.Run(ctx, command.RunInput{Command: "sleep 60", Wait: seconds(0)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Stop(ctx, v.ID) })
	past := int64(1000)
	for words, in := range map[string]command.Follow{"regular expression": {Stop: true, WaitFor: "("}, "past the end": {Stop: true, Since: &past}} {
		if _, err := c.Follow(ctx, v.ID, in); !refusedWith(err, 400, words) {
			t.Errorf("Follow = %v, want a refusal with %q", err, words)
		}
		if v, err = c.Get(ctx, v.ID, 0); err != nil || v.State != command.Running {
			t.Fatalf("after a refused stop = %+v, %v; want it running", v, err)
		}
	}
}

func TestTypingNeverHidesWhatWasPrintedBefore(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	const unseen = "got ready\r\n"
	start := func() command.View {
		t.Helper()
		v, err := c.Run(ctx, command.RunInput{Command: "rm -f go; stty -echo; echo one; until [ -e go ]; do sleep 0.01; done; echo got ready; read x; sleep 0.3; echo got $x; sleep 60", Terminal: true, WaitFor: "one"})
		if err != nil || v.Output != "one\r\n" {
			t.Fatalf("Run = %+v, %v", v, err)
		}
		t.Cleanup(func() { _, _ = c.Stop(ctx, v.ID) })
		put(t, filepath.Join(home, "go"), "", 0o644)
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if data, _ := os.ReadFile(v.OutputFile); strings.HasSuffix(string(data), unseen) {
				return v
			}
			if time.Now().After(deadline) {
				t.Fatal("it never printed the rest")
			}
		}
	}

	before := start()
	v, err := c.Type(ctx, before.ID, command.TypeInput{Input: "x", Enter: true, WaitFor: "got"})
	if err != nil || v.Output != "got x\r\n" || v.Earlier != int64(len(unseen)) || v.EarlierOffset == nil || *v.EarlierOffset != *before.NextOffset {
		t.Fatalf("Type = %+v, %v; want how much came before the typing, and where", v, err)
	}
	if v, err = c.Follow(ctx, v.ID, command.Follow{Since: v.EarlierOffset}); err != nil || v.Output != unseen+"got x\r\n" {
		t.Errorf("Follow from there = %+v, %v", v, err)
	}
	if v, err = c.Type(ctx, v.ID, command.TypeInput{Input: "y", Wait: seconds(0)}); err != nil || v.Earlier != 0 || v.EarlierOffset != nil {
		t.Errorf("Type after everything was shown = %+v, %v", v, err)
	}

	before = start()
	v, err = c.Type(ctx, before.ID, command.TypeInput{Input: "x", Enter: true, WaitFor: "got", Since: before.NextOffset})
	if err != nil || v.Output != unseen+"got x\r\n" || v.Earlier != 0 {
		t.Errorf("Type with since = %+v, %v; want all output after it, once the new output matches", v, err)
	}
	past := int64(1000)
	if _, err = c.Type(ctx, before.ID, command.TypeInput{Input: "x", Since: &past}); !refusedWith(err, 400, "past the end") {
		t.Errorf("Type with since past the end = %v", err)
	}
}

func TestATerminalTakesInputAndKeys(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	v, err := c.Run(ctx, command.RunInput{Command: `test -t 0 && test -t 1 && stty size && echo "$TERM"; read -p 'name? ' n; echo "hi $n"; cat; echo over; sleep 30`, Terminal: true, WaitFor: `name\? $`})
	if err != nil || !*v.Matched || !strings.HasPrefix(v.Output, "40 120\r\ndumb\r\n") {
		t.Fatalf("Run = %+v, %v; want a prompt on a 120x40 terminal", v, err)
	}
	if v, err = c.Type(ctx, v.ID, command.TypeInput{Input: "ada", Enter: true}); err != nil || v.Output != "ada\r\nhi ada\r\n" {
		t.Fatalf("Type = %+v, %v; want only what came after the input", v, err)
	}
	if v, err = c.Type(ctx, v.ID, command.TypeInput{Key: "ctrl-d", WaitFor: "over"}); err != nil || !*v.Matched {
		t.Fatalf("ctrl-d = %+v, %v; want cat to end", v, err)
	}
	if v, err = c.Type(ctx, v.ID, command.TypeInput{Key: "ctrl-c", Wait: seconds(20)}); err != nil {
		t.Fatal(err)
	}
	if v, err = c.Get(ctx, v.ID, 20); err != nil || v.State != command.Exited || *v.ExitCode != 130 {
		t.Fatalf("after ctrl-c = %+v, %v; want it interrupted", v, err)
	}
	if _, err := c.Type(ctx, v.ID, command.TypeInput{Input: "x"}); !refusedWith(err, 400, "run_command with terminal starts it again") {
		t.Errorf("Type into a command that ended = %v", err)
	}
	if v, err = c.Run(ctx, command.RunInput{Command: "sleep 30", Wait: seconds(0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Type(ctx, v.ID, command.TypeInput{Input: "x"}); !refusedWith(err, 400, "no terminal") {
		t.Errorf("Type without a terminal = %v", err)
	}
	if _, err := c.Type(ctx, v.ID, command.TypeInput{}); !refusedWith(err, 400, "give input") {
		t.Errorf("Type of nothing = %v", err)
	}
}

func TestStoppingATerminalLeavesNoProcessOfAnyGroup(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("finding a session's other process groups needs Linux's /proc")
	}
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("needs bash")
	}
	for name, how := range map[string]struct {
		timeout string
		state   command.State
	}{"stop": {"", command.Stopped}, "timeout": {"3s", command.TimedOut}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, home := newClient(t)
			ctx := context.Background()
			v, err := c.Run(ctx, command.RunInput{Command: "PS1='ready> ' exec " + shell + " --norc -i", Terminal: true, Timeout: how.timeout, WaitFor: "ready> $"})
			if err != nil || !*v.Matched {
				t.Fatalf("Run = %+v, %v; want a prompt", v, err)
			}
			for _, line := range []string{
				`(trap "" TERM HUP; sh -c 'echo $PPID' >one; while :; do sleep 0.1; done) &`,
				`(trap "" TERM HUP; sh -c 'echo $PPID' >two; while :; do sleep 0.1; done)`,
			} {
				if _, err := c.Type(ctx, v.ID, command.TypeInput{Input: line, Enter: true}); err != nil {
					t.Fatal(err)
				}
			}
			var pids []int
			groups := map[int]bool{}
			for _, file := range []string{"one", "two"} {
				var pid int
				for deadline := time.Now().Add(5 * time.Second); pid == 0; time.Sleep(10 * time.Millisecond) {
					data, _ := os.ReadFile(filepath.Join(home, file))
					if pid, _ = strconv.Atoi(strings.TrimSpace(string(data))); time.Now().After(deadline) {
						t.Fatal("a child never started")
					}
				}
				group, err := syscall.Getpgid(pid)
				if err != nil {
					t.Fatal(err)
				}
				pids, groups[group] = append(pids, pid), true
			}
			if len(groups) != 2 {
				t.Fatalf("the jobs share a process group, so this test proves nothing")
			}
			if how.timeout == "" {
				v, err = c.Stop(ctx, v.ID)
			} else {
				v, err = c.Get(ctx, v.ID, 20)
			}
			if err != nil || v.State != how.state {
				t.Fatalf("%s = %+v, %v", name, v, err)
			}
			for deadline := time.Now().Add(9 * time.Second); alive(pids[0]) || alive(pids[1]); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("a job of %v outlived the terminal", pids)
				}
			}
		})
	}
}

func TestAStopSignalsEachProcessOnce(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("telling processes apart needs Linux's /proc")
	}
	t.Parallel()
	c, home := newClient(t)
	ctx := context.Background()
	const counting = `(trap "echo got >>child" TERM; touch up; for i in {1..100}; do sleep 0.02; done) &
trap "echo got >>leader; sleep 0.5; exit 0" TERM
while [ ! -e up ]; do sleep 0.01; done; echo ready; while :; do sleep 0.05; done`
	v, err := c.Run(ctx, command.RunInput{Command: counting, WaitFor: "ready"})
	if err != nil || !*v.Matched {
		t.Fatalf("Run = %+v, %v", v, err)
	}
	if v, err = c.Stop(ctx, v.ID); err != nil || v.State != command.Stopped {
		t.Fatalf("Stop = %+v, %v", v, err)
	}
	for _, name := range []string{"leader", "child"} {
		if data, err := os.ReadFile(filepath.Join(home, name)); err != nil || string(data) != "got\n" {
			t.Errorf("the %s got SIGTERM %d times, %v; want once", name, strings.Count(string(data), "got"), err)
		}
	}
}
