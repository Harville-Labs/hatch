package command

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type gate struct {
	shut    atomic.Bool
	reached chan string
	open    chan struct{}
}

func newGate() *gate { return &gate{reached: make(chan string, 100), open: make(chan struct{})} }

func (g *gate) pass(path string) {
	if g.shut.Load() {
		g.reached <- path
		<-g.open
	}
}

func within[T any](t *testing.T, what string, do func() (T, error)) T {
	t.Helper()
	type answer struct {
		v   T
		err error
	}
	answers := make(chan answer, 1)
	go func() {
		v, err := do()
		answers <- answer{v, err}
	}()
	select {
	case a := <-answers:
		if a.err != nil {
			t.Fatalf("%s: %v", what, a.err)
		}
		return a.v
	case <-time.After(5 * time.Second):
		t.Fatalf("%s waited for a slow disk", what)
		panic("unreachable")
	}
}

func ids(l Listing) []string {
	var all []string
	for _, c := range l.Commands {
		all = append(all, c.ID)
	}
	return all
}

func TestASlowDiskStallsOnlyTheCommandThatWaitsForIt(t *testing.T) {
	ctx := context.Background()
	disk := newGate()
	var full atomic.Bool
	r := runnerOn(t, t.TempDir(), func(path string) bool {
		disk.pass(path)
		return full.Load()
	})
	unsaved, err := r.Run(ctx, RunInput{Command: "until [ -e go ]; do sleep 0.01; done", Wait: new(int)})
	if err != nil {
		t.Fatal(err)
	}
	full.Store(true)
	if err := os.WriteFile(filepath.Join(r.Home, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err := r.Get(ctx, unsaved.ID, 20); err != nil || !strings.Contains(v.Warning, "may be missing") {
		t.Fatalf("Get = %+v, %v; want an end that couldn't be saved", v, err)
	}
	full.Store(false)
	disk.shut.Store(true)
	started := make(chan View, 1)
	go func() {
		v, err := r.Run(ctx, RunInput{Command: "echo late"})
		if err != nil {
			t.Error(err)
		}
		started <- v
	}()
	for path := ""; !strings.HasSuffix(path, recordSuffix) || strings.Contains(path, unsaved.ID); {
		select {
		case path = <-disk.reached:
		case <-time.After(5 * time.Second):
			t.Fatal("the start never reached the disk")
		}
	}
	for range 3 {
		if l := within(t, "List", r.List); !slices.Equal(ids(l), []string{unsaved.ID}) {
			t.Errorf("List = %+v; want no command that hasn't started", l)
		}
		within(t, "Get", func() (View, error) { return r.Get(ctx, unsaved.ID, 0) })
	}
	disk.shut.Store(false)
	close(disk.open)
	v := <-started
	if v.State != Exited || v.Output != "late\n" {
		t.Errorf("Run on a slow disk = %+v", v)
	}
	if l := within(t, "List", r.List); !slices.Equal(ids(l), []string{v.ID, unsaved.ID}) {
		t.Errorf("List = %+v; want the late one first", l)
	}
}

func TestStartsThatRaceKeepTheLimitAndTheOrder(t *testing.T) {
	ctx := context.Background()
	r := runnerOn(t, t.TempDir(), func(string) bool {
		time.Sleep(time.Millisecond)
		return false
	})
	var wg sync.WaitGroup
	var refused atomic.Int32
	for range maxRunning + 8 {
		wg.Go(func() {
			if _, err := r.Run(ctx, RunInput{Command: "sleep 60", Wait: new(int)}); errors.Is(err, ErrInvalid) {
				refused.Add(1)
			} else if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	l, err := r.List()
	if err != nil || len(l.Commands) != maxRunning || refused.Load() != 8 {
		t.Errorf("%d commands run and %d were refused, %v; want %d and 8", len(l.Commands), refused.Load(), err, maxRunning)
	}
	after, err := (&Runner{Home: r.Home, Dir: r.Dir}).List()
	if err != nil || !slices.Equal(ids(after), ids(l)) {
		t.Errorf("List = %v, but by when they started %v, %v", ids(l), ids(after), err)
	}
	for _, id := range ids(l) {
		wg.Go(func() { _, _ = r.Stop(ctx, id) })
	}
	wg.Wait()
}

func TestStartsThatRaceKeepTheLatestCommandsAndNoHalfStartedOne(t *testing.T) {
	ctx := context.Background()
	r := runnerOn(t, t.TempDir(), func(string) bool { return false })
	var starts, looks sync.WaitGroup
	done := make(chan struct{})
	for range 3 {
		looks.Go(func() {
			for !isClosed(done) {
				l, err := r.List()
				if err != nil {
					t.Error(err)
				}
				for _, id := range ids(l) {
					v, err := r.Get(ctx, id, 20)
					if errors.Is(err, ErrNotFound) {
						continue
					}
					if err != nil || v.State != Exited || v.Output != "x\n" {
						t.Errorf("Get of a listed command = %+v, %v", v, err)
					}
				}
			}
		})
	}
	for range 8 {
		starts.Go(func() {
			for range 10 {
				if v, err := r.Run(ctx, RunInput{Command: "echo x"}); err != nil || v.Output != "x\n" {
					t.Errorf("Run = %+v, %v", v, err)
				}
			}
		})
	}
	starts.Wait()
	close(done)
	looks.Wait()
	if _, err := r.Run(ctx, RunInput{Command: "echo x"}); err != nil {
		t.Fatal(err)
	}
	l, err := r.List()
	files, _ := os.ReadDir(r.Dir)
	if err != nil || len(l.Commands) != Kept || len(files) != 2*Kept {
		t.Errorf("%d commands and %d files are kept, %v; want %d and two for each", len(l.Commands), len(files), err, Kept)
	}
}

func TestACommandThatCannotStartLeavesNothing(t *testing.T) {
	r := runnerOn(t, t.TempDir(), func(string) bool { return false })
	shell := r.Shell
	r.Shell = func([]string) *exec.Cmd { return exec.Command(filepath.Join(r.Home, "missing")) }
	for range maxRunning + 1 {
		if _, err := r.Run(context.Background(), RunInput{Command: "true"}); err == nil || errors.Is(err, ErrInvalid) {
			t.Fatalf("Run without a shell = %v; want its cause", err)
		}
	}
	files, _ := os.ReadDir(r.Dir)
	if l, err := r.List(); err != nil || len(l.Commands) != 0 || len(files) != 0 {
		t.Errorf("List = %+v, %v, with files %v; want nothing", l, err, files)
	}
	r.Shell = shell
	if _, err := r.Run(context.Background(), RunInput{Command: "true"}); err != nil {
		t.Errorf("Run = %v; want room", err)
	}
}
