package command

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestATerminalsOutputIsKeptAgainOnceTheDiskHasRoom(t *testing.T) {
	ctx := context.Background()
	var full atomic.Bool
	r := runnerOn(t, t.TempDir(), func(string) bool { return full.Load() })
	r.disk.write = func(f *os.File, data []byte) (int, error) {
		if full.Load() {
			n, _ := f.Write(data[:min(3, len(data))])
			return n, syscall.ENOSPC
		}
		return f.Write(data)
	}
	v, err := r.Run(ctx, RunInput{Command: "stty -echo; echo ready; while read x; do eval \"$x\"; done; exit 3", Terminal: true, WaitFor: "ready"})
	if err != nil || !*v.Matched || v.Warning != "" {
		t.Fatalf("Run = %+v, %v", v, err)
	}
	before := *v.NextOffset
	step := func(input, waitFor string) View {
		t.Helper()
		v, err := r.Type(ctx, v.ID, TypeInput{Input: input, Enter: true, WaitFor: waitFor})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	full.Store(true)
	cut := step("printf 'abcdef\\n'", "abc")
	if cut.Output != "abc" || !strings.Contains(cut.Warning, "output is missing") {
		t.Errorf("output on a full disk = %+v; want what fit, and a warning", cut)
	}
	if v := step("head -c 1000000 /dev/zero | tr '\\0' x; touch went-on", ""); v.State != Running {
		t.Errorf("Type = %+v; want it to run on", v)
	}
	eventually(t, "running on with a full disk", func() bool {
		_, err := os.Stat(r.Home + "/went-on")
		return err == nil
	})
	full.Store(false)
	if v := step("echo later", "later"); !*v.Matched || !strings.HasSuffix(v.Output, "later\r\n") || !strings.Contains(v.Warning, "output is missing") {
		t.Errorf("output once there is room = %+v; want it kept, and the warning", v)
	}
	if v, err := r.Type(ctx, v.ID, TypeInput{Key: "ctrl-d"}); err != nil {
		t.Fatalf("Type = %+v, %v", v, err)
	}
	last, err := r.Follow(ctx, v.ID, Follow{Since: cut.NextOffset, Wait: 20, WaitFor: "never"})
	if err != nil || last.State != Exited || !strings.HasSuffix(last.Output, "later\r\n") || !strings.Contains(last.Warning, "output is missing") {
		t.Errorf("Follow = %+v, %v; want the rest from the offset of the full disk", last, err)
	}
	if v, err := r.Follow(ctx, v.ID, Follow{Since: &before}); err != nil || v.Output != "abc"+last.Output {
		t.Errorf("Follow from before = %+v, %v; want both parts", v, err)
	}
	again := &Runner{Home: r.Home, Dir: r.Dir}
	if v, err := again.Get(ctx, v.ID, 0); err != nil || !strings.Contains(v.Warning, "output is missing") {
		t.Errorf("Get after a restart = %+v, %v; want the warning", v, err)
	}
}
