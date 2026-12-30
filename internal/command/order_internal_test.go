package command

import (
	"context"
	"path/filepath"
	"testing"
)

func TestALongCommandThatJustEndedOutlivesShorterOnesStartedAfterIt(t *testing.T) {
	home := t.TempDir()
	r := runnerOn(t, home, func(string) bool { return false })
	ctx, background, second := context.Background(), 0, 10
	build, err := r.Run(ctx, RunInput{Command: "until [ -e done ]; do sleep 0.02; done; echo built", Wait: &background})
	if err != nil {
		t.Fatal(err)
	}
	for range Kept - 1 {
		if _, err := r.Run(ctx, RunInput{Command: "true", Wait: &second}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Run(ctx, RunInput{Command: "touch " + filepath.Join(home, "done"), Wait: &second}); err != nil {
		t.Fatal(err)
	}
	if v, err := r.Get(ctx, build.ID, second); err != nil || v.State != Exited {
		t.Fatalf("the build = %+v, %v; want it over", v, err)
	}
	for range 3 {
		if _, err := r.Run(ctx, RunInput{Command: "true", Wait: &second}); err != nil {
			t.Fatal(err)
		}
	}
	if v, err := r.Get(ctx, build.ID, 0); err != nil || v.Output != "built\n" {
		t.Fatalf("the build after a few more commands = %+v, %v; want its output", v, err)
	}
}
