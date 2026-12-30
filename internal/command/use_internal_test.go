package command

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type heldContext struct {
	context.Context
	gate *gate
}

func (c heldContext) Err() error {
	c.gate.pass("")
	return c.Context.Err()
}

func TestACommandStaysWhileACallReadsIt(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		maxOutput int64
		later     int
	}{
		"past the count": {0, Kept + 1},
		"past the bytes": {10, keptAnyway + 1},
	} {
		r := runnerOn(t, t.TempDir(), func(string) bool { return false })
		r.maxOutput = tt.maxOutput
		read, err := r.Run(ctx, RunInput{Command: "echo still here"})
		if err != nil {
			t.Fatal(err)
		}
		hold := newGate()
		hold.shut.Store(true)
		answer := make(chan View, 1)
		go func() {
			v, err := r.Follow(heldContext{ctx, hold}, read.ID, Follow{WaitFor: "never"})
			if err != nil {
				t.Errorf("%s: Follow = %v", name, err)
			}
			answer <- v
		}()
		<-hold.reached
		for range tt.later {
			if _, err := r.Run(ctx, RunInput{Command: "echo another"}); err != nil {
				t.Fatal(err)
			}
		}
		hold.shut.Store(false)
		close(hold.open)
		if v := <-answer; v.Output != "still here\n" || *v.NextOffset != int64(len(v.Output)) {
			t.Errorf("%s: Follow = %+v; want the output it was reading", name, v)
		}
		eventually(t, "dropping it once no call reads it", func() bool {
			_, err := os.Stat(filepath.Join(r.Dir, read.ID+outputSuffix))
			return os.IsNotExist(err)
		})
	}
}

func TestACommandOverTheBoundStaysWhileItsOutputIsSearched(t *testing.T) {
	ctx := context.Background()
	r := runnerOn(t, t.TempDir(), func(string) bool { return false })
	r.maxOutput = 1000
	big, err := r.Run(ctx, RunInput{Command: "printf %05000d 0; echo needle"})
	if err != nil {
		t.Fatal(err)
	}
	search := func() View {
		t.Helper()
		v, err := r.Run(ctx, RunInput{Command: "grep -c needle " + big.OutputFile})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for n := range keptAnyway - 1 {
		if v := search(); v.Output != "1\n" {
			t.Fatalf("search %d = %+v; want the output still there", n+1, v)
		}
	}
	eventually(t, "dropping it after enough later commands", func() bool { return strings.Contains(search().Output, "No such file") })
}
