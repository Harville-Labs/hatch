package command_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Harville-Labs/hatch/internal/command"
)

func put(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestAnEditKeepsTheFilesModeAndLink(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	path := filepath.Join(home, "run.sh")
	put(t, path, "one\ntwo\nthree\n", 0o750)
	if err := os.Symlink("run.sh", filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	got, err := c.Edit(ctx, command.EditInput{Path: "~/link", Edits: []command.Edit{{OldText: "two", NewText: "2"}, {OldText: "three\n", NewText: "3\n4\n"}}})
	if err != nil || got.Path != path || got.Size != 10 || got.Replacements != 2 || got.Excerpt != "1\tone\n2\t2\n3\t3\n4\t4\n" {
		t.Fatalf("Edit = %+v, %v", got, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "one\n2\n3\n4\n" {
		t.Errorf("the file holds %q, %v", data, err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode() != 0o750 {
		t.Errorf("the file has mode %v, %v", info.Mode(), err)
	}
	if info, err := os.Lstat(filepath.Join(home, "link")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the edit replaced the link: %v", err)
	}
}

func TestARefusedEditLeavesTheFileAlone(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	put(t, filepath.Join(home, "text"), "a\nb\n", 0o644)
	put(t, filepath.Join(home, "binary"), "a\xff", 0o644)
	put(t, filepath.Join(home, "big"), strings.Repeat("a", 4<<20+1), 0o644)
	edits := []command.Edit{{OldText: "a", NewText: "c"}, {OldText: "gone", NewText: "d"}}
	for path, want := range map[string]struct {
		status int
		words  string
	}{"text": {400, "edit 2 of 2"}, "binary": {400, "isn't UTF-8 text"}, "big": {400, "over 4 MiB"}, "missing": {404, "write_file"}, ".": {400, "isn't a regular file"}, "": {400, "path is required"}} {
		if _, err := c.Edit(ctx, command.EditInput{Path: path, Edits: edits}); !refusedWith(err, want.status, want.words) {
			t.Errorf("Edit(%q) = %v, want %d with %q", path, err, want.status, want.words)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(home, "text")); string(data) != "a\nb\n" {
		t.Errorf("a refused edit left %q", data)
	}
}

func TestLinesReadOnUntilTheFileEnds(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	put(t, filepath.Join(home, "f"), "1\n2\n3\n4\nlast", 0o644)
	got, err := c.ReadLines(ctx, command.LinesInput{Path: "f", Line: 2, Lines: 2})
	if err != nil || got.Content != "2\n3\n" || got.StartLine != 2 || got.NextLine != 4 || got.Size != 12 || got.NextOffset != 0 {
		t.Fatalf("ReadLines = %+v, %v", got, err)
	}
	if got, err = c.ReadLines(ctx, command.LinesInput{Path: "f", Line: 4}); err != nil || got.Content != "4\nlast" || got.NextLine != 0 {
		t.Fatalf("the last lines = %+v, %v", got, err)
	}
	if _, err = c.ReadLines(ctx, command.LinesInput{Path: "f", Line: 6}); !refusedWith(err, 400, "ends at line 5") {
		t.Errorf("a line past the end = %v", err)
	}

	long := "<" + strings.Repeat("é<", 40000)
	whole := "a\n" + long + "\n" + strings.Repeat("\"tail\"\n", 20000)
	put(t, filepath.Join(home, "long"), whole, 0o644)
	var all strings.Builder
	for line, calls := int64(1), 0; line != 0; calls++ {
		got, err = c.ReadLines(ctx, command.LinesInput{Path: "long", Line: line})
		if err != nil || got.StartLine != line || (got.NextLine != 0 && got.NextLine <= line) || calls > 100 {
			t.Fatalf("ReadLines(%d) = next %d, %v; want progress", line, got.NextLine, err)
		}
		if data, _ := json.Marshal(got); len(data) > 41_000 {
			t.Fatalf("ReadLines(%d) takes %d bytes of JSON", line, len(data))
		}
		all.WriteString(got.Content)
		for offset := got.NextOffset; offset != 0; {
			rest, err := c.Read(ctx, command.ReadInput{Path: "long", Offset: offset})
			if err != nil || (rest.NextOffset != 0 && rest.NextOffset <= offset) {
				t.Fatalf("Read(%d) = next %d, %v", offset, rest.NextOffset, err)
			}
			if end := strings.IndexByte(rest.Content, '\n'); end >= 0 {
				all.WriteString(rest.Content[:end+1])
				break
			}
			all.WriteString(rest.Content)
			offset = rest.NextOffset
		}
		line = got.NextLine
	}
	if all.String() != whole {
		t.Errorf("the parts hold %d bytes, want %d", all.Len(), len(whole))
	}
}

func TestAnAnswerStaysShortAsJSONUnlessALimitAsksForMore(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	size := func(v any, err error) int {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(v)
		return len(data)
	}
	put(t, filepath.Join(home, "angles"), strings.Repeat("<", 200_000), 0o644)
	put(t, filepath.Join(home, "binary"), strings.Repeat("\xff", 200_000), 0o644)
	for _, path := range []string{"angles", "binary"} {
		if n := size(c.Read(ctx, command.ReadInput{Path: path})); n > 41_000 {
			t.Errorf("a read of %s takes %d bytes of JSON", path, n)
		}
		if f, err := c.Read(ctx, command.ReadInput{Path: path, Limit: 100_000}); err != nil || f.NextOffset != 100_000 {
			t.Errorf("a read of %s with a limit ends at %d, %v", path, f.NextOffset, err)
		}
	}
	for _, in := range []command.RunInput{{Command: "cat angles"}, {Command: "cat binary"}, {Command: "cat angles; cat binary >&2", SeparateStderr: true}} {
		if n := size(c.Run(ctx, in)); n > 41_500 {
			t.Errorf("%q answers %d bytes of JSON", in.Command, n)
		}
	}
	for range command.Kept {
		if _, err := c.Run(ctx, command.RunInput{Command: "true # " + strings.Repeat("<", 1000)}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := c.List(ctx)
	if n := size(l, err); n > 45_000 || l.Omitted+len(l.Commands) != command.Kept || l.Omitted == 0 {
		t.Errorf("the list answers %d bytes of JSON with %d commands and %d left out", n, len(l.Commands), l.Omitted)
	}
}

func TestEditsAndAppendsAtOnceAllLand(t *testing.T) {
	c, home := newClient(t)
	ctx := context.Background()
	const writers = 24
	var lines, want strings.Builder
	for i := range writers {
		fmt.Fprintf(&lines, "old %d.\n", i)
		fmt.Fprintf(&want, "new %d.\n", i)
	}
	put(t, filepath.Join(home, "f"), lines.String(), 0o644)
	if err := os.Symlink("f", filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range writers {
		path := []string{"f", "link"}[i%2]
		wg.Go(func() {
			edit := command.Edit{OldText: fmt.Sprintf("old %d.", i), NewText: fmt.Sprintf("new %d.", i)}
			if _, err := c.Edit(ctx, command.EditInput{Path: path, Edits: []command.Edit{edit}}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := c.Write(ctx, command.WriteInput{Path: path, Content: "+\n", Append: true}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	want.WriteString(strings.Repeat("+\n", writers))
	if data, err := os.ReadFile(filepath.Join(home, "f")); err != nil || string(data) != want.String() {
		t.Errorf("the file holds %q, %v; want every edit and append", data, err)
	}
}
