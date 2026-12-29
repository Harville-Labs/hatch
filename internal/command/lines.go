package command

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
)

// ReadLines answers whole lines, and the start of a line only when it alone is
// too long for an answer.
func (r *Runner) ReadLines(ctx context.Context, in LinesInput) (File, error) {
	if in.Path == "" || in.Line < 0 || in.Lines < 0 {
		return File{}, fmt.Errorf("%w: path is required, and line and lines can't be negative", ErrInvalid)
	}
	path := r.resolve(in.Path)
	f, info, err := openRegular(path)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	first := max(in.Line, 1)
	offset, err := skipLines(ctx, f, first)
	if err != nil {
		return File{}, err
	}
	data, err := io.ReadAll(io.NewSectionReader(f, offset, answerBudget+1))
	if err != nil {
		return File{}, fileError(err)
	}
	size := max(info.Size(), offset+int64(len(data)))
	taken, lines, cut := takeLines(data, in.Lines)
	if !isText(taken) {
		return File{}, fmt.Errorf("%w: %s isn't UTF-8 text here; read it with offset and limit", ErrInvalid, path)
	}
	end := offset + int64(len(taken))
	out := File{Path: path, Size: size, Encoding: utf8Encoding, Content: string(taken), StartLine: first}
	if cut {
		out.NextOffset = end
		if _, err := skipLines(ctx, io.NewSectionReader(f, end, size-end), 2); err == nil {
			out.NextLine = first + 1
		}
	} else if end < size {
		out.NextLine = first + lines
	}
	return out, nil
}

// takeLines answers up to most lines of data that fit one answer, how many,
// and whether it had to cut the first one.
func takeLines(data []byte, most int64) (taken []byte, lines int64, cut bool) {
	fits := fitStart(data, answerBudget)
	end := 0
	for i := range fits {
		if data[i] == '\n' {
			end = i + 1
			if lines++; lines == most {
				return data[:end], lines, false
			}
		}
	}
	if fits == len(data) {
		if end < fits {
			lines++
		}
		return data, lines, false
	}
	if lines > 0 {
		return data[:end], lines, false
	}
	return wholeRunes(data[:fits]), 1, true
}

// skipLines answers the offset where line starts in f.
func skipLines(ctx context.Context, f io.Reader, line int64) (int64, error) {
	in := bufio.NewReaderSize(f, searchPart)
	offset := int64(0)
	for at := int64(1); at < line; {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		part, err := in.ReadSlice('\n')
		offset += int64(len(part))
		if err == nil {
			at++
			if _, err = in.Peek(1); err != nil && !errors.Is(err, io.EOF) {
				return 0, fileError(err)
			}
			if err == nil {
				continue
			}
			at--
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if !errors.Is(err, io.EOF) {
			return 0, fileError(err)
		}
		return 0, fmt.Errorf("%w: the file ends at line %d", ErrInvalid, at)
	}
	return offset, nil
}
