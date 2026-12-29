package command

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Harville-Labs/hatch/crew/task"
)

const (
	// answerBudget is the most JSON bytes the text of one answer takes. Clients
	// such as Claude Code move an answer over 50,000 characters out of the
	// agent's sight.
	answerBudget = 40_000
	stderrBudget = 12_000
	markerRoom   = 64

	listedID        = 64
	listedCommand   = 200
	listedDirectory = 1 << 10

	longestEscape = 1 << 10
	escape        = 0x1b
	bell          = 0x07
)

func runeCost(r rune, width int) int {
	switch {
	case r == '"', r == '\\', r == '\n', r == '\t', r == '\r':
		return 2
	case r < ' ', r == '<', r == '>', r == '&', r == '\u2028', r == '\u2029':
		return 6
	case r == utf8.RuneError:
		return 3
	}
	return width
}

func fitStart(data []byte, budget int) int {
	n := 0
	for n < len(data) {
		r, width := utf8.DecodeRune(data[n:])
		if budget -= runeCost(r, width); budget < 0 {
			break
		}
		n += width
	}
	return n
}

func fitEnd(data []byte, budget int) int {
	n := len(data)
	for n > 0 {
		r, width := utf8.DecodeLastRune(data[:n])
		if budget -= runeCost(r, width); budget < 0 {
			break
		}
		n -= width
	}
	return n
}

func leftOut(head, tail []byte, omitted int64) string {
	return fmt.Sprintf("%s\n[%d bytes left out]\n%s", head, omitted, tail)
}

func shorten(s string, budget int) string {
	data := []byte(s)
	if fitStart(data, budget) == len(data) {
		return s
	}
	head, tail := fitStart(data, budget/4), fitEnd(data, budget/4*3)
	return leftOut(data[:head], data[tail:], int64(tail-head))
}

// whole is how much of data ends between runes and terminal escapes, so that
// the rest can be read later without breaking either.
func whole(data []byte) int {
	data = data[:runeEnd(data)]
	for i := 0; i < len(data); {
		if data[i] != escape {
			i++
			continue
		}
		width := escapeWidth(data[i:])
		if width == 0 {
			if len(data)-i <= longestEscape {
				return i
			}
			width = 1
		}
		i += width
	}
	return len(data)
}

func runeEnd(data []byte) int {
	for cut := len(data) - 1; cut >= 0 && cut >= len(data)-utf8.UTFMax; cut-- {
		if utf8.RuneStart(data[cut]) {
			if !utf8.FullRune(data[cut:]) {
				return cut
			}
			break
		}
	}
	return len(data)
}

func escapeWidth(data []byte) int {
	if len(data) < 2 {
		return 0
	}
	switch data[1] {
	case '[':
		for i, b := range data[2:] {
			if b < ' ' || b > '?' {
				return i + 3
			}
		}
		return 0
	case ']':
		end := bytes.IndexAny(data[2:], string([]byte{bell, escape}))
		switch {
		case end < 0:
			return 0
		case data[2+end] == bell:
			return end + 3
		case len(data) == end+3:
			return 0
		}
		return end + 4
	}
	return 2
}

func (v View) valid() View {
	v.Output = strings.ToValidUTF8(v.Output, "\uFFFD")
	v.Stderr = strings.ToValidUTF8(v.Stderr, "\uFFFD")
	return v
}

// Clean makes a view safe to show and bounds it, whatever the workspace
// answered.
func (v View) Clean(since bool) View {
	clean := func(s string) string { return strings.TrimSpace(task.Strip(s)) }
	budget := answerBudget
	if v.Stderr != "" {
		budget -= stderrBudget
		v.Stderr = shorten(clean(v.Stderr), stderrBudget+markerRoom)
	}
	if since {
		clean = task.Strip
	}
	v.Output = shorten(clean(v.Output), budget+markerRoom)
	return v
}

// Clean makes a listing safe to show and bounds it, as a view's Clean does.
func (l Listing) Clean() Listing {
	size := 0
	l.Commands = append([]Summary{}, l.Commands...)
	for i, s := range l.Commands {
		s.ID = task.Clean(s.ID, listedID)
		s.Command = task.Clean(s.Command, listedCommand)
		s.Directory = task.Clean(s.Directory, listedDirectory)
		if data, err := json.Marshal(s); err == nil {
			size += len(data)
		}
		if size > answerBudget {
			l.Omitted += len(l.Commands) - i
			l.Commands = l.Commands[:i]
			break
		}
		l.Commands[i] = s
	}
	return l
}
