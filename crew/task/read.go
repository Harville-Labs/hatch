package task

import (
	"bufio"
	"bytes"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Harville-Labs/hatch/crew/harness"
)

const maxLine = 1 << 20

// Turn is what one turn's output says.
type Turn struct {
	Session  string
	Answer   string
	Error    string
	Progress []string
	Done     bool
	// Texts is everything the agent said, for finding pull request links.
	Texts []string
}

// ReadTurn reads one turn's JSON lines. The answer is the harness's final
// answer, or else the last thing the agent said. Lines longer than 1 MiB and
// lines that aren't events are skipped.
func ReadTurn(h harness.Harness, out []byte) Turn {
	var t Turn
	var lastText string
	for line := range lines(out) {
		e := h.Event(line)
		if t.Session == "" {
			t.Session = e.Session
		}
		if e.Text != "" {
			lastText = e.Text
			t.Texts = append(t.Texts, e.Text)
			t.Progress = appendStep(t.Progress, "said: "+e.Text)
		}
		if e.Progress != "" {
			t.Progress = appendStep(t.Progress, e.Progress)
		}
		if e.Answer != "" {
			t.Answer = e.Answer
		}
		if e.Error != "" {
			t.Error = e.Error
		}
		t.Done = t.Done || e.Done
	}
	if t.Answer == "" && t.Error == "" {
		t.Answer = lastText
	}
	t.Answer = Clean(t.Answer, MaxAnswer)
	t.Error = Clean(t.Error, MaxError)
	return t
}

func lines(out []byte) func(yield func([]byte) bool) {
	return func(yield func([]byte) bool) {
		r := bufio.NewReaderSize(bytes.NewReader(out), maxLine)
		skipping := false
		for {
			line, err := r.ReadSlice('\n')
			switch {
			case errors.Is(err, bufio.ErrBufferFull):
				skipping = true
				continue
			case skipping:
				skipping = false
			case len(line) > 0 && !yield(line):
				return
			}
			if err != nil {
				return
			}
		}
	}
}

func appendStep(steps []string, step string) []string {
	steps = append(steps, Clean(oneLine(step), MaxStep))
	if len(steps) > MaxProgress {
		steps = steps[len(steps)-MaxProgress:]
	}
	return steps
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var ansi = regexp.MustCompile(`\x1b(\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)

// Clean makes agent output safe to show: valid UTF-8, no terminal escapes or
// control characters but newlines and tabs, at most limit bytes.
func Clean(s string, limit int) string {
	return truncate(strings.TrimSpace(Strip(s)), limit)
}

// Strip is Clean without its limit, keeping the space around s.
func Strip(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = ansi.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

var pullRequest = regexp.MustCompile(`https://[A-Za-z0-9.-]+/[A-Za-z0-9._~/-]+/(pull/[0-9]+|-/merge_requests/[0-9]+)\b`)

// PullRequests finds GitHub pull request and GitLab merge request links in
// what the agent said, at most 10, each once.
func PullRequests(texts ...string) []string {
	var found []string
	seen := map[string]bool{}
	for _, t := range texts {
		for _, u := range pullRequest.FindAllString(t, -1) {
			if !seen[u] && len(found) < 10 {
				seen[u] = true
				found = append(found, u)
			}
		}
	}
	return found
}
