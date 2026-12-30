package command

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestADeletedSpareFolderIsReplacedAndNeverFollowedAsALink(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	r := runnerOn(t, home, func(path string) bool { return strings.HasPrefix(path, home) })
	elsewhere := t.TempDir()
	used := map[string]bool{}
	for name, plant := range map[string]func(dir string) error{
		"deleted":            func(string) error { return nil },
		"replaced by a link": func(dir string) error { return os.Symlink(elsewhere, dir) },
		"made by another":    func(dir string) error { return os.Mkdir(dir, 0o777) },
	} {
		v, err := r.Run(ctx, RunInput{Command: "read x; echo out", Terminal: true, Wait: new(int)})
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(v.OutputFile)
		if used[dir] || strings.HasPrefix(dir, home) {
			t.Errorf("%s: output went to %s again", name, dir)
		}
		used[dir] = true
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := plant(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Type(ctx, v.ID, TypeInput{Enter: true}); err != nil {
			t.Fatal(err)
		}
		if v, err = r.Get(ctx, v.ID, 20); err != nil || v.State != Exited {
			t.Errorf("%s: Get = %+v, %v", name, v, err)
		}
		next, err := r.Run(ctx, RunInput{Command: "echo next"})
		if err != nil || next.Output != "next\n" || filepath.Dir(next.OutputFile) == dir {
			t.Errorf("%s: Run = %+v, %v; want its output in a fresh folder", name, next, err)
		}
		if info, err := os.Stat(filepath.Dir(next.OutputFile)); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: the fresh folder has mode %v, %v", name, info, err)
		}
		if err := os.RemoveAll(filepath.Dir(next.OutputFile)); err != nil {
			t.Fatal(err)
		}
		for _, planted := range []string{dir, elsewhere} {
			if files, _ := os.ReadDir(planted); len(files) != 0 {
				t.Errorf("%s: hatch wrote %v into %s", name, files, planted)
			}
		}
	}
}
