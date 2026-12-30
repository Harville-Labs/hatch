package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"time"

	"github.com/Harville-Labs/hatch/crew/task"
)

const (
	searchPart  = 64 << 10
	searchCarry = 16 << 10
	searchLeast = 500 * time.Millisecond

	boundaryPart = 4 * longestEscape
)

func logPart(file string, offset, most int64) ([]byte, int64, error) {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	data, err := io.ReadAll(io.NewSectionReader(f, offset, min(most, max(info.Size()-offset, 0))))
	return data, info.Size(), err
}

type part struct {
	text      string
	omitted   int64
	next      int64
	remaining int64
}

func startAndEnd(file string, budget int, ended bool) (part, error) {
	head, size, err := logPart(file, 0, int64(budget))
	if err != nil {
		return part{}, err
	}
	if int64(len(head)) == size && fitStart(head, budget) == len(head) {
		if !ended {
			head = head[:whole(head)]
		}
		return part{text: string(head), next: int64(len(head))}, nil
	}
	head = head[:fitStart(head, budget/4)]
	from := max(int64(len(head)), size-int64(budget/4*3))
	tail, _, err := logPart(file, from, size-from)
	if err != nil {
		return part{}, err
	}
	next := size
	if !ended {
		tail = tail[:whole(tail)]
		next = from + int64(len(tail))
	}
	cut := fitEnd(tail, budget/4*3)
	omitted := from + int64(cut) - int64(len(head))
	return part{text: leftOut(head, tail[cut:], omitted), omitted: omitted, next: next}, nil
}

func after(file string, since int64, budget int, ended bool) (part, error) {
	data, size, err := logPart(file, since, int64(budget))
	if err != nil {
		return part{}, err
	}
	if since > size {
		return part{}, fmt.Errorf("%w: since is past the end of the output, which holds %d bytes; pass the nextOffset of an earlier answer", ErrInvalid, size)
	}
	fits := fitStart(data, budget)
	more := since+int64(fits) < size
	if more || !ended {
		fits = whole(data[:fits])
	}
	out := part{text: string(data[:fits]), next: since + int64(fits)}
	if more {
		out.remaining = size - out.next
	}
	return out, nil
}

func boundary(file string, from, end int64) (int64, error) {
	from = max(min(from, end), end-boundaryPart)
	data, _, err := logPart(file, from, end-from)
	return from + int64(whole(data)), err
}

func compile(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	if len(pattern) > MaxPattern {
		return nil, fmt.Errorf("%w: waitFor holds at most %d bytes", ErrInvalid, MaxPattern)
	}
	re, err := regexp.Compile("(?m)" + pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: waitFor must be a Go regular expression (RE2, so no lookaround or backreferences): %w", ErrInvalid, err)
	}
	return re, nil
}

type search struct {
	re     *regexp.Regexp
	until  time.Time
	seen   []byte
	next   int64
	unread int64
	found  bool
}

func (s *search) add(text string) bool {
	window := append(s.seen, text...)
	if s.re.Match(window) {
		s.found = true
		return true
	}
	if cut := len(window) - searchCarry; cut > 0 {
		window = window[cut:]
		if line := bytes.IndexByte(window, '\n'); line >= 0 {
			window = window[line+1:]
		}
	}
	s.seen = bytes.Clone(window)
	return false
}

func (s *search) read(ctx context.Context, file string, ended bool) (bool, error) {
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		data, size, err := logPart(file, s.next, searchPart)
		if err != nil {
			return false, err
		}
		last := s.next+int64(len(data)) >= size
		if !last || !ended {
			data = data[:whole(data)]
		}
		if line := bytes.LastIndexByte(data, '\n'); !last && line >= 0 {
			data = data[:line+1]
		}
		if len(data) == 0 {
			return false, nil
		}
		s.next += int64(len(data))
		if s.unread = 0; !last {
			s.unread = size - s.next
		}
		if s.add(task.Strip(string(data))) {
			return true, nil
		}
		if last || !time.Now().Before(s.until) {
			return false, nil
		}
	}
}
