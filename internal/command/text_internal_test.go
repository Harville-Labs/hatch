package command

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadingOnFromAnyOffsetLosesNothing(t *testing.T) {
	want := strings.Repeat("héllo \x1b[1;31mrëd\x1b[0m \x1b]8;;http://x\x1b\\link\x1b]8;;\a <&> \"q\" 日本語\n", 3000)
	file := filepath.Join(t.TempDir(), "log")
	for _, ended := range []bool{true, false} {
		if err := os.WriteFile(file, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		for since, calls := int64(0), 0; since < int64(len(want)); calls++ {
			p, err := after(file, since, 997, ended)
			if err != nil || p.next <= since || calls > len(want) {
				t.Fatalf("after(%d) = %d, %v; want progress", since, p.next, err)
			}
			if !utf8.ValidString(p.text) || strings.HasSuffix(p.text, "\x1b") || strings.HasSuffix(p.text, "\x1b[1;") {
				t.Fatalf("a part splits a rune or an escape: %q", p.text)
			}
			if data, _ := json.Marshal(p.text); len(data) > 997+2 {
				t.Fatalf("a part takes %d bytes of JSON, over its budget", len(data))
			}
			if more := p.next < int64(len(want)); more != (p.remaining > 0) {
				t.Fatalf("remaining = %d at %d of %d", p.remaining, p.next, len(want))
			}
			got.WriteString(p.text)
			since = p.next
		}
		if got.String() != want {
			t.Errorf("the parts don't add up to the output (ended %v)", ended)
		}
	}
}

func TestAnUnfinishedRuneOrEscapeWaitsForItsEnd(t *testing.T) {
	for _, tt := range []struct {
		data string
		want int
	}{
		{"ab", 2}, {"a\xc3", 1}, {"\xc3", 0}, {"a\x1b", 1}, {"a\x1b[3", 1}, {"a\x1b[31m", 6}, {"a\x1b[31mb", 7},
		{"a\x1b]0;title", 1}, {"a\x1b]0;title\x1b", 1}, {"a\x1b]0;t\x1b\\", 8}, {"a\x1b]0;t\a", 7}, {"a\x1b=b", 4},
		{"\x1b[" + strings.Repeat("1", 2000), 2002},
	} {
		if got := whole([]byte(tt.data)); got != tt.want {
			t.Errorf("whole(%.20q) = %d, want %d", tt.data, got, tt.want)
		}
	}
}

func TestTypingStartsItsAnswerAtAWholeRuneAndEscape(t *testing.T) {
	file := filepath.Join(t.TempDir(), "log")
	long := strings.Repeat("é\x1b[1mx", 5000)
	for _, tt := range []struct {
		printed string
		shown   int64
		tail    string
	}{
		{"one\ntwo", 4, ""},
		{"one\nr\xc3", 4, "\xc3"},
		{"one\nr\x1b[3", 4, "\x1b[3"},
		{"one\n\x1b]0;ti", 4, "\x1b]0;ti"},
		{long + "\x1b[3", 0, "\x1b[3"},
		{long, int64(len(long)), ""},
		{"cut", 100, ""},
	} {
		if err := os.WriteFile(file, []byte(tt.printed), 0o600); err != nil {
			t.Fatal(err)
		}
		size := int64(len(tt.printed))
		if got, err := boundary(file, tt.shown, size); err != nil || tt.printed[got:] != tt.tail {
			t.Errorf("boundary of %.20q... = %d of %d, %v; want it to leave %q", tt.printed, got, size, err, tt.tail)
		}
	}
}

func TestSearchFindsAMatchAcrossReadsAndKeepsOnlyTheLastLines(t *testing.T) {
	for _, tt := range []struct {
		pattern string
		parts   []string
		want    bool
	}{
		{"listening on [0-9]+", []string{"liste", "ning o", "n 80"}, true},
		{"^ready$", []string{"not ready", "\nrea", "dy\n"}, true},
		{"^ready", []string{"not ", "ready"}, false},
		{">>> $", []string{"1\n>>", "> "}, true},
		{"a\nb", []string{"a", "\n", "b"}, true},
		{"absent", []string{"abs", "ence"}, false},
		{"end", []string{strings.Repeat("x\n", 40000), "en", "d"}, true},
	} {
		s := &search{re: regexp.MustCompile("(?m)" + tt.pattern)}
		found := false
		for _, p := range tt.parts {
			found = found || s.add(p)
			if len(s.seen) > searchCarry {
				t.Fatalf("%q keeps %d bytes", tt.pattern, len(s.seen))
			}
		}
		if found != tt.want {
			t.Errorf("%q in %.40q = %v, want %v", tt.pattern, tt.parts, found, tt.want)
		}
	}
}

func TestTheKeysTheSchemaListsAreTheKeysAccepted(t *testing.T) {
	for _, name := range KeyNames() {
		if typed, err := keystrokes(TypeInput{Input: "x", Key: name, Enter: true}); err != nil || typed[0] != 'x' || !strings.HasSuffix(typed, "\r") {
			t.Errorf("key %s = %q, %v", name, typed, err)
		}
	}
	if _, err := keystrokes(TypeInput{Key: "ctrl-x"}); err == nil || !strings.Contains(err.Error(), "ctrl-c") {
		t.Errorf("an unknown key: %v, want the keys it may be", err)
	}
}

func TestACommandMovesThroughItsPhases(t *testing.T) {
	for _, tt := range []struct {
		events []event
		want   phase
	}{
		{[]event{commandEnded, processesEnded}, gone},
		{[]event{stopAsked, commandEnded, processesEnded}, gone},
		{[]event{commandEnded, stopAsked}, clearing},
		{[]event{stopAsked, stopAsked}, stopping},
		{[]event{processesEnded}, running},
		{[]event{commandEnded, processesEnded, stopAsked}, gone},
	} {
		p := running
		for _, e := range tt.events {
			if to, ok := p.next(e); ok {
				p = to
			}
		}
		if p != tt.want {
			t.Errorf("%v ends in %d, want %d", tt.events, p, tt.want)
		}
	}
}
