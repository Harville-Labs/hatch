package command

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditsApplyInOrderAndAllOrNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		text  string
		edits []Edit
		want  string
		count int
		words string
	}{
		"one match":                       {"a\nb\nc\n", []Edit{{OldText: "b\n", NewText: "B\nB\n"}}, "a\nB\nB\nc\n", 1, ""},
		"a later edit sees the earlier":   {"one", []Edit{{OldText: "one", NewText: "two"}, {OldText: "two", NewText: "three"}}, "three", 2, ""},
		"deletion":                        {"keep drop", []Edit{{OldText: " drop"}}, "keep", 1, ""},
		"every occurrence":                {"x x x", []Edit{{OldText: "x", NewText: "yy", ReplaceAll: true}}, "yy yy yy", 3, ""},
		"no match":                        {"a", []Edit{{OldText: "z", NewText: "y"}}, "", 0, "edit 1 of 1: oldText isn't in the file as it is now; read the file again"},
		"no match in the second edit":     {"a", []Edit{{OldText: "a", NewText: "b"}, {OldText: "a", NewText: "c"}}, "", 0, "edit 2 of 2: oldText isn't in the file"},
		"several matches":                 {"x\ny\nx\n", []Edit{{OldText: "x", NewText: "z"}}, "", 0, "edit 1 of 1: oldText occurs 2 times, on lines 1, 3;"},
		"matches that overlap":            {"aaa", []Edit{{OldText: "aa", NewText: "b"}}, "", 0, "oldText occurs 2 times, on line 1;"},
		"a file with CRLF line ends":      {"a\r\nb\r\n", []Edit{{OldText: "a\nb", NewText: "c"}}, "", 0, `ends its lines with \r\n`},
		"empty oldText":                   {"a", []Edit{{NewText: "b"}}, "", 0, "oldText is empty"},
		"an edit that changes nothing":    {"a", []Edit{{OldText: "a", NewText: "a"}}, "", 0, "are the same"},
		"no edits":                        {"a", nil, "", 0, "1 to 100 edits"},
		"a result over the size limit":    {strings.Repeat("a", 1<<20), []Edit{{OldText: "a", NewText: "aaaaaaaaaa", ReplaceAll: true}}, "", 0, "would grow over 4 MiB"},
		"many matches name the first few": {strings.Repeat("x\n", 12), []Edit{{OldText: "x", NewText: "y"}}, "", 0, "occurs 12 times, on lines 1, 2, 3, 4, 5, 6, 7, 8, 9, 10 and more"},
	} {
		got, _, count, err := applyEdits(tt.text, tt.edits)
		if tt.words != "" {
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tt.words) {
				t.Errorf("%s: %v, want a refusal with %q", name, err, tt.words)
			}
			continue
		}
		if err != nil || got != tt.want || count != tt.count {
			t.Errorf("%s: %q with %d replacements, %v; want %q with %d", name, got, count, err, tt.want, tt.count)
		}
	}
}

func TestTheExcerptShowsWhereEachChangeEndedUp(t *testing.T) {
	text := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n"
	edits := []Edit{{OldText: "10\n", NewText: "ten\n"}, {OldText: "2\n3\n", NewText: "a\nb\nc\nd\n"}}
	got, changed, _, err := applyEdits(text, edits)
	if err != nil {
		t.Fatal(err)
	}
	want := "1\t1\n2\ta\n3\tb\n4\tc\n5\td\n6\t4\n7\t5\n...\n10\t8\n11\t9\n12\tten\n13\t11\n14\t12\n"
	if e := excerpt(got, changed); e != want {
		t.Errorf("excerpt = %q\nwant      %q", e, want)
	}
}

func TestTheExcerptStaysShort(t *testing.T) {
	got, changed, _, err := applyEdits(strings.Repeat(strings.Repeat("<", 300)+"\n", 5000), []Edit{{OldText: "<<<", NewText: ">", ReplaceAll: true}})
	if err != nil {
		t.Fatal(err)
	}
	e := excerpt(got, changed)
	if cost := fitStart([]byte(e), excerptBudget+markerRoom); cost != len(e) {
		t.Errorf("the excerpt of 500000 changes takes more than %d bytes of JSON", excerptBudget)
	}
}

func TestAnEditRefusesAFileAnotherProcessChangedMeanwhile(t *testing.T) {
	for name, change := range map[string]func(path string) error{
		"appended to": func(path string) error { return appendTo(path, []byte("theirs\n"), 0o644) },
		"replaced":    func(path string) error { return replace(path, []byte("thr\n"), 0o644, nil) },
		"deleted":     os.Remove,
	} {
		path := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		o, err := readOriginal(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := change(path); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(path)
		if err := o.replaceWith("two\n", replace); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "read it again") {
			t.Errorf("an edit of a file %s = %v, want a refusal", name, err)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Errorf("the edit overwrote a file %s: %q", name, after)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) > 1 {
			t.Errorf("the refused edit left %v", entries)
		}
	}
}
