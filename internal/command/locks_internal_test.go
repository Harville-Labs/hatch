package command

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestASlowWriteDelaysNoOtherFile(t *testing.T) {
	r := runnerOn(t, t.TempDir(), func(string) bool { return false })
	disk := newGate()
	r.disk.replace = func(path string, data []byte, mode fs.FileMode, unchanged func() error) error {
		if filepath.Base(path) == "slow" {
			disk.pass(path)
		}
		return replace(path, data, mode, unchanged)
	}
	if err := os.WriteFile(filepath.Join(r.Home, "other"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	disk.shut.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := r.Write(WriteInput{Path: "slow", Content: "slow\n"})
		done <- err
	}()
	<-disk.reached
	within(t, "Edit", func() (Edited, error) {
		return r.Edit(EditInput{Path: "other", Edits: []Edit{{OldText: "one", NewText: "two"}}})
	})
	within(t, "Write", func() (Written, error) { return r.Write(WriteInput{Path: "new", Content: "new\n"}) })
	within(t, "append", func() (Written, error) { return r.Write(WriteInput{Path: "other", Content: "three\n", Append: true}) })
	close(disk.open)
	if err := <-done; err != nil {
		t.Error(err)
	}
	for name, want := range map[string]string{"slow": "slow\n", "new": "new\n", "other": "two\nthree\n"} {
		if got, err := os.ReadFile(filepath.Join(r.Home, name)); err != nil || string(got) != want {
			t.Errorf("%s holds %q, %v; want %q", name, got, err, want)
		}
	}
}

func TestEditsThroughEveryNameOfAFileTakeTurns(t *testing.T) {
	r := runnerOn(t, t.TempDir(), func(string) bool { return false })
	r.disk.replace = func(path string, data []byte, mode fs.FileMode, unchanged func() error) error {
		time.Sleep(time.Millisecond)
		return replace(path, data, mode, unchanged)
	}
	if err := os.Mkdir(filepath.Join(r.Home, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"link": "dir/file", "linked-dir": "dir"} {
		if err := os.Symlink(target, filepath.Join(r.Home, link)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for _, name := range []string{"dir/file", "linked-dir/file"} {
		wg.Go(func() {
			if _, err := r.Write(WriteInput{Path: name, Content: "end\n"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	names := []string{"dir/file", "link", "linked-dir/file", "~/dir/../dir/file"}
	const edits = 40
	for i := range edits {
		wg.Go(func() {
			in := EditInput{Path: names[i%len(names)], Edits: []Edit{{OldText: "end\n", NewText: fmt.Sprintf("edit %d\nend\n", i)}}}
			if _, err := r.Edit(in); err != nil {
				t.Errorf("edit %d through %s: %v", i, in.Path, err)
			}
		})
	}
	wg.Wait()
	text, err := os.ReadFile(filepath.Join(r.Home, "dir", "file"))
	if err != nil || strings.Count(string(text), "\n") != edits+1 {
		t.Errorf("the file holds %q, %v; want every edit", text, err)
	}
	if len(r.files.held) != 0 {
		t.Errorf("%d locks are left behind", len(r.files.held))
	}
}
