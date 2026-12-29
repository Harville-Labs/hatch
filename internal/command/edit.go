package command

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const (
	maxEditFile   = 4 << 20
	maxEdits      = 100
	excerptLines  = 2
	excerptWidth  = 200
	excerptMost   = 60
	excerptBudget = 12_000
	linesNamed    = 10
)

func (r *Runner) Edit(in EditInput) (Edited, error) {
	if in.Path == "" {
		return Edited{}, fmt.Errorf("%w: path is required", ErrInvalid)
	}
	path := r.target(in.Path)
	f, info, err := openRegular(path)
	if err != nil {
		if errors.Is(err, ErrMissing) {
			err = fmt.Errorf("%w; write_file makes a new one", err)
		}
		return Edited{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxEditFile+1))
	switch {
	case err != nil:
		return Edited{}, fileError(err)
	case len(data) > maxEditFile:
		return Edited{}, fmt.Errorf("%w: %s is over %d MiB, too large to edit here; change it with run_command, such as sed or a script", ErrInvalid, path, maxEditFile>>20)
	case !isText(data):
		return Edited{}, fmt.Errorf("%w: %s isn't UTF-8 text; change it with run_command", ErrInvalid, path)
	}
	text, changed, replacements, err := applyEdits(string(data), in.Edits)
	if err != nil {
		return Edited{}, fmt.Errorf("%w; no edit was made", err)
	}
	if err := replace(path, []byte(text), info.Mode().Perm()); err != nil {
		return Edited{}, fileError(err)
	}
	return Edited{Path: path, Size: int64(len(text)), Replacements: replacements, Excerpt: excerpt(text, changed)}, nil
}

// span is a changed part of a text, from start up to end.
type span struct{ start, end int }

// applyEdits makes edits in order and answers the new text and what changed in
// it.
func applyEdits(text string, edits []Edit) (string, []span, int, error) {
	if len(edits) == 0 || len(edits) > maxEdits {
		return "", nil, 0, fmt.Errorf("%w: edits holds 1 to %d edits", ErrInvalid, maxEdits)
	}
	var changed []span
	replacements := 0
	for i, e := range edits {
		refuse := func(format string, args ...any) error {
			return fmt.Errorf("%w: edit %d of %d: %s", ErrInvalid, i+1, len(edits), fmt.Sprintf(format, args...))
		}
		switch {
		case e.OldText == "":
			return "", nil, 0, refuse("oldText is empty; name the text to replace, or write the whole file with write_file")
		case e.OldText == e.NewText:
			return "", nil, 0, refuse("oldText and newText are the same")
		case strings.ContainsRune(e.NewText, 0):
			return "", nil, 0, refuse("newText holds a NUL byte")
		}
		at := occurrences(text, e.OldText, e.ReplaceAll)
		switch {
		case len(at) == 0 && strings.Contains(strings.ReplaceAll(text, "\r\n", "\n"), e.OldText):
			return "", nil, 0, refuse("oldText isn't in the file, which ends its lines with \\r\\n; write them that way in oldText and newText")
		case len(at) == 0:
			return "", nil, 0, refuse("oldText isn't in the file as it is now; read the file again and copy the text exactly, indentation included")
		case len(at) > 1 && !e.ReplaceAll:
			return "", nil, 0, refuse("oldText occurs %d times, on %s; add lines around it until it occurs once, or set replaceAll", len(at), lineNames(text, at))
		case len(text)+len(at)*(len(e.NewText)-len(e.OldText)) > maxEditFile:
			return "", nil, 0, refuse("the file would grow over %d MiB", maxEditFile>>20)
		}
		text, changed = splice(text, at, len(e.OldText), e.NewText, changed)
		replacements += len(at)
	}
	return text, changed, replacements, nil
}

func occurrences(text, old string, apart bool) []int {
	step := 1
	if apart {
		step = len(old)
	}
	var at []int
	for from := 0; from <= len(text); {
		i := strings.Index(text[from:], old)
		if i < 0 {
			break
		}
		at = append(at, from+i)
		from += i + step
	}
	return at
}

func lineNames(text string, at []int) string {
	var names []string
	for _, i := range at[:min(len(at), linesNamed)] {
		names = append(names, strconv.Itoa(1+strings.Count(text[:i], "\n")))
	}
	if len(names) == 1 || names[0] == names[len(names)-1] {
		return "line " + names[0]
	}
	named := "lines " + strings.Join(names, ", ")
	if len(at) > linesNamed {
		named += " and more"
	}
	return named
}

// splice replaces width bytes at each of at, and moves the spans changed
// earlier along with the text.
func splice(text string, at []int, width int, by string, changed []span) (string, []span) {
	var b strings.Builder
	var now []span
	last := 0
	for _, i := range at {
		b.WriteString(text[last:i])
		now = append(now, span{b.Len(), b.Len() + len(by)})
		b.WriteString(by)
		last = i + width
	}
	b.WriteString(text[last:])
	moved := func(offset int, end bool) int {
		n, _ := slices.BinarySearch(at, offset+1)
		if n == 0 {
			return offset
		}
		if from := at[n-1]; offset < from+width {
			if end {
				return now[n-1].end
			}
			return now[n-1].start
		}
		return offset + n*(len(by)-width)
	}
	for _, s := range changed {
		now = append(now, span{moved(s.start, false), moved(s.end, true)})
	}
	return b.String(), now
}

// excerpt shows the changed lines of text with their numbers, in at most
// excerptMost lines of at most excerptWidth bytes.
func excerpt(text string, changed []span) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	show := map[int]bool{}
	starts := make([]int, len(lines))
	for i := 1; i < len(lines); i++ {
		starts[i] = starts[i-1] + len(lines[i-1]) + 1
	}
	lineOf := func(offset int) int {
		n, _ := slices.BinarySearch(starts, offset+1)
		return max(n-1, 0)
	}
	slices.SortFunc(changed, func(a, b span) int { return a.start - b.start })
	for _, s := range changed {
		if len(show) > excerptMost {
			break
		}
		last := lineOf(max(s.end-1, s.start))
		for i := max(lineOf(s.start)-excerptLines, 0); i <= min(last+excerptLines, len(lines)-1) && len(show) <= excerptMost; i++ {
			show[i] = true
		}
	}
	var numbers []int
	for i := range show {
		numbers = append(numbers, i)
	}
	slices.Sort(numbers)
	var b strings.Builder
	for n, i := range numbers {
		if n == excerptMost {
			b.WriteString("[more changes left out; read_file shows them]\n")
			break
		}
		if n > 0 && numbers[n-1] != i-1 {
			b.WriteString("...\n")
		}
		line := strings.TrimSuffix(lines[i], "\r")
		if len(line) > excerptWidth {
			line = line[:runeEnd([]byte(line[:excerptWidth]))] + "…"
		}
		fmt.Fprintf(&b, "%d\t%s\n", i+1, line)
	}
	return shorten(b.String(), excerptBudget)
}
