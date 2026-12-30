package command

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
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
	path, unlock := r.lockTarget(in.Path)
	defer unlock()
	o, err := readOriginal(path)
	if err != nil {
		if errors.Is(err, ErrMissing) {
			err = fmt.Errorf("%w; write_file makes a new one", err)
		}
		return Edited{}, err
	}
	text, changed, replacements, err := applyEdits(o.text, in.Edits)
	if err == nil {
		err = o.replaceWith(text, r.store().disk.replace)
	}
	if err != nil {
		return Edited{}, fmt.Errorf("%w; no edit was made", err)
	}
	return Edited{Path: o.path, Size: int64(len(text)), Replacements: replacements, Excerpt: excerpt(text, changed)}, nil
}

type original struct {
	path string
	info fs.FileInfo
	text string
}

func readOriginal(path string) (original, error) {
	f, info, err := openRegular(path)
	if err != nil {
		return original{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxEditFile+1))
	switch {
	case err != nil:
		return original{}, fileError(err)
	case len(data) > maxEditFile:
		return original{}, fmt.Errorf("%w: %s is over %d MiB, too large to edit here; change it with run_command, such as sed or a script", ErrInvalid, path, maxEditFile>>20)
	case !isText(data):
		return original{}, fmt.Errorf("%w: %s isn't UTF-8 text; change it with run_command", ErrInvalid, path)
	}
	return original{path: path, info: info, text: string(data)}, nil
}

func (o original) replaceWith(text string, replace replaceFile) error {
	err := replace(o.path, []byte(text), o.info.Mode().Perm(), o.unchanged)
	if err == nil || errors.Is(err, ErrInvalid) {
		return err
	}
	return fileError(err)
}

func (o original) unchanged() error {
	now, err := os.Stat(o.path)
	if err != nil || !os.SameFile(now, o.info) || now.Size() != o.info.Size() || !now.ModTime().Equal(o.info.ModTime()) {
		return fmt.Errorf("%w: another process changed %s during the edit; read it again, then edit what it holds now", ErrInvalid, o.path)
	}
	return nil
}

type span struct{ start, end int }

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
