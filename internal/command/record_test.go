package command_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/command"
)

func TestFinishedCommandsOutliveTheServerAndRunningOnesReadInterrupted(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	done, err := c.Run(ctx, command.RunInput{Command: "echo kept; echo oops >&2; exit 3", SeparateStderr: true})
	if err != nil {
		t.Fatal(err)
	}
	cut, err := c.Run(ctx, command.RunInput{Command: "echo so far; sleep 30", WaitFor: "far"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Stop(ctx, cut.ID) })

	dir := filepath.Join(home, ".commands")
	junk := map[string]string{
		"caaaaaaaaaaaa.json": `{"id":"caaaaaaaaaaaa","comm`,
		"caaaaaaaaaaaa.log":  "output of a torn record",
		"cbbbbbbbbbbbb.log":  "output without a record",
		"ccccccccccccc.json": `{"id":"` + done.ID + `","state":"exited","exitCode":0,"startedAt":"2026-01-01T00:00:00Z"}`,
		"cdddddddddddd.json": `{"id":"cdddddddddddd","state":"dancing","startedAt":"2026-01-01T00:00:00Z"}`,
		"ceeeeeeeeeeee.log":  "",
		"notes.txt":          "someone else's",
	}
	for name, content := range junk {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	again := serve(t, home)
	list, err := again.List(ctx)
	if err != nil || len(list.Commands) != 4 {
		t.Fatalf("List after a restart = %+v, %v; want the two commands, and the two that left only output", list, err)
	}
	list.Commands = slices.DeleteFunc(list.Commands, func(s command.Summary) bool {
		output, orphan := junk[s.ID+".log"]
		if !orphan {
			return false
		}
		if v, err := again.Get(ctx, s.ID, 0); err != nil || v.Output != output || v.State != command.Interrupted || !strings.Contains(s.Command, "lost this command's record") {
			t.Errorf("output whose record is torn or missing = %+v, %v; want it readable", v, err)
		}
		return true
	})
	if newest, oldest := list.Commands[0], list.Commands[1]; newest.ID != cut.ID || newest.State != command.Interrupted || newest.Command != "echo so far; sleep 30" ||
		oldest.ID != done.ID || oldest.ExitCode == nil || *oldest.ExitCode != 3 || oldest.Directory != home || oldest.StartedAt.IsZero() {
		t.Errorf("List = %+v; want the newest first", list.Commands)
	}
	if v, err := again.Get(ctx, done.ID, 0); err != nil || v.Output != "kept\n" || v.Stderr != "oops\n" || v.State != command.Exited || *v.ExitCode != 3 {
		t.Errorf("Get of a finished command = %+v, %v", v, err)
	}
	if v, err := again.Get(ctx, cut.ID, 5); err != nil || v.Output != "so far\n" || v.State != command.Interrupted || v.ExitCode != nil {
		t.Errorf("Get of a command the restart cut off = %+v, %v", v, err)
	}
	if v, err := again.Stop(ctx, cut.ID); err != nil || v.State != command.Interrupted {
		t.Errorf("Stop of a command the restart cut off = %+v, %v", v, err)
	}
	if _, err := again.Type(ctx, cut.ID, command.TypeInput{Input: "x"}); !refusedWith(err, 400, "terminal") {
		t.Errorf("Type into it = %v", err)
	}
	for _, empty := range []string{"ccccccccccccc.json", "cdddddddddddd.json", "ceeeeeeeeeeee.log"} {
		if _, err := os.Stat(filepath.Join(dir, empty)); !os.IsNotExist(err) {
			t.Errorf("%s, which holds nothing to read, is kept: %v", empty, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Errorf("a file that isn't a command's is gone: %v", err)
	}
}

func TestRecordsArePrivateAndNeverHoldInput(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	if _, err := c.Run(ctx, command.RunInput{Command: "wc -c", Stdin: "hunter2"}); err != nil {
		t.Fatal(err)
	}
	v, err := c.Run(ctx, command.RunInput{Command: "stty -echo; echo ready; read x; echo got it", Terminal: true, WaitFor: "ready"})
	if err != nil {
		t.Fatal(err)
	}
	if v, err = c.Type(ctx, v.ID, command.TypeInput{Input: "hunter2", Enter: true, WaitFor: "got it"}); err != nil || !*v.Matched {
		t.Fatalf("Type = %+v, %v", v, err)
	}
	if v, err = c.Get(ctx, v.ID, 20); err != nil || v.State != command.Exited {
		t.Fatalf("Get = %+v, %v; want it to end", v, err)
	}
	dir := filepath.Join(home, ".commands")
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the directory has mode %v, %v", info.Mode(), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 4 {
		t.Fatalf("%d files, %v; want a record and a log for each command", len(entries), err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if info, _ := e.Info(); err != nil || info.Mode().Perm() != 0o600 || strings.Contains(string(data), "hunter2") {
			t.Errorf("%s: mode %v, %v, holds %q", e.Name(), info.Mode(), err, data)
		}
	}
}

func TestTheOldestCommandsGoWithTheirFiles(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	var ids []string
	for range command.Kept + 2 {
		v, err := c.Run(ctx, command.RunInput{Command: "true", SeparateStderr: true})
		if err != nil {
			t.Fatal(err)
		}
		if ids = append(ids, v.ID); len(ids) == command.Kept/2 {
			c = serve(t, home)
		}
	}
	if _, err := c.Get(ctx, ids[1], 0); !refusedWith(err, 404, "list_commands") {
		t.Errorf("Get of a command that was dropped = %v", err)
	}
	if _, err := c.Get(ctx, ids[2], 0); err != nil {
		t.Errorf("Get of the oldest command kept = %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(home, ".commands")); err != nil || len(entries) != 3*command.Kept {
		t.Errorf("%d files, %v; want three for each command kept", len(entries), err)
	}
}

func TestHatchsOwnCommandsAreNeitherListedNorTakeRoom(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	theirs, err := c.Run(ctx, command.RunInput{Command: "echo theirs"})
	if err != nil {
		t.Fatal(err)
	}
	for range command.Kept + 1 {
		v, err := c.Run(ctx, command.RunInput{Command: "echo own", Internal: true})
		if err != nil {
			t.Fatal(err)
		}
		if v, err = c.Get(ctx, v.ID, 0); err != nil || v.Output != "own\n" {
			t.Fatalf("Get of hatch's own command = %+v, %v; want it readable by id", v, err)
		}
	}
	for name, c := range map[string]*command.Client{"": c, " after a restart": serve(t, home)} {
		if l, err := c.List(ctx); err != nil || len(l.Commands) != 1 || l.Commands[0].ID != theirs.ID {
			t.Errorf("List%s = %+v, %v; want only the caller's command", name, l, err)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(home, ".commands")); err != nil || len(entries) > command.Kept {
		t.Errorf("hatch's own commands left %d files, %v; want them bounded", len(entries), err)
	}
}
