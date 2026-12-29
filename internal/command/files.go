package command

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"
)

const (
	utf8Encoding   = "utf-8"
	base64Encoding = "base64"

	binaryRead = answerBudget / 4 * 3
)

func (r *Runner) Read(in ReadInput) (File, error) {
	if in.Path == "" || in.Offset < 0 || in.Limit < 0 {
		return File{}, fmt.Errorf("%w: path is required, and offset and limit can't be negative", ErrInvalid)
	}
	path := r.resolve(in.Path)
	f, info, err := openRegular(path)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	limit := int64(answerBudget)
	if in.Limit > 0 {
		limit = min(in.Limit, MaxContent)
	}
	data, err := io.ReadAll(io.NewSectionReader(f, in.Offset, limit))
	if err != nil {
		return File{}, fileError(err)
	}
	out := File{Path: path, Size: max(info.Size(), in.Offset+int64(len(data))), Encoding: utf8Encoding}
	if in.Offset+int64(len(data)) < out.Size {
		data = wholeRunes(data)
	}
	text := isText(data)
	switch {
	case in.Limit > 0:
	case text:
		data = data[:fitStart(data, answerBudget)]
	default:
		data = data[:min(len(data), binaryRead)]
	}
	if end := in.Offset + int64(len(data)); end < out.Size {
		out.NextOffset = end
	}
	if text {
		out.Content = string(data)
	} else {
		out.Content, out.Encoding = base64.StdEncoding.EncodeToString(data), base64Encoding
	}
	return out, nil
}

func openRegular(path string) (*os.File, fs.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, fileError(err)
	}
	info, err := f.Stat()
	if err != nil {
		return nil, nil, errors.Join(fileError(err), f.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.Join(fmt.Errorf("%w: %s isn't a regular file; list a directory with run_command", ErrInvalid, path), f.Close())
	}
	return f, info, nil
}

func isText(data []byte) bool { return utf8.Valid(data) && !bytes.ContainsRune(data, 0) }

func wholeRunes(data []byte) []byte {
	if end := runeEnd(data); end > 0 {
		return data[:end]
	}
	return data
}

func (r *Runner) Write(in WriteInput) (Written, error) {
	data := []byte(in.Content)
	switch in.Encoding {
	case "", utf8Encoding:
	case base64Encoding:
		var err error
		if data, err = base64.StdEncoding.DecodeString(in.Content); err != nil {
			return Written{}, fmt.Errorf("%w: content isn't base64: %w", ErrInvalid, err)
		}
	default:
		return Written{}, fmt.Errorf("%w: encoding must be utf-8 or base64", ErrInvalid)
	}
	if in.Path == "" || len(data) > MaxContent {
		return Written{}, fmt.Errorf("%w: path is required, and content holds at most %d KiB; write more with append", ErrInvalid, MaxContent>>10)
	}
	r.files.Lock()
	defer r.files.Unlock()
	path := r.target(in.Path)
	mode := fs.FileMode(0o644)
	info, err := os.Stat(path)
	switch {
	case err == nil && !info.Mode().IsRegular():
		return Written{}, fmt.Errorf("%w: %s isn't a regular file", ErrInvalid, path)
	case err == nil:
		mode = info.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return Written{}, fileError(err)
	}
	if in.Executable {
		mode |= 0o111
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Written{}, fileError(err)
	}
	if in.Append {
		err = appendTo(path, data, mode)
	} else {
		err = replace(path, data, mode, nil)
	}
	if err != nil {
		return Written{}, fileError(err)
	}
	if info, err = os.Stat(path); err != nil {
		return Written{}, fileError(err)
	}
	return Written{Path: path, Size: info.Size()}, nil
}

func (r *Runner) target(path string) string {
	path = r.resolve(path)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	return path
}

func appendTo(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Chmod(mode), f.Close())
}

func replace(path string, data []byte, mode fs.FileMode, unchanged func() error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), tempPrefix+"*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close())
	if err == nil && unchanged != nil {
		err = unchanged()
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

func fileError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return fmt.Errorf("%w: %w", ErrInvalid, err)
}
