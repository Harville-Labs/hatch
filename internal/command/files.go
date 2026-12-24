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
)

func (r *Runner) Read(in ReadInput) (File, error) {
	if in.Path == "" || in.Offset < 0 || in.Limit < 0 {
		return File{}, fmt.Errorf("%w: path is required, and offset and limit can't be negative", ErrInvalid)
	}
	path := r.resolve(in.Path)
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return File{}, fileError(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return File{}, fileError(err)
	}
	if !info.Mode().IsRegular() {
		return File{}, fmt.Errorf("%w: %s isn't a regular file; list a directory with run_command", ErrInvalid, path)
	}
	limit := int64(defaultRead)
	if in.Limit > 0 {
		limit = min(in.Limit, MaxContent)
	}
	data, err := io.ReadAll(io.NewSectionReader(f, in.Offset, limit))
	if err != nil {
		return File{}, fileError(err)
	}
	end := in.Offset + int64(len(data))
	out := File{Path: path, Size: max(info.Size(), end), Encoding: utf8Encoding}
	if end < out.Size {
		data = wholeRunes(data)
		end = in.Offset + int64(len(data))
		out.NextOffset = end
	}
	if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
		out.Content = string(data)
	} else {
		out.Content, out.Encoding = base64.StdEncoding.EncodeToString(data), base64Encoding
	}
	return out, nil
}

func wholeRunes(data []byte) []byte {
	for cut := len(data) - 1; cut > 0 && cut >= len(data)-utf8.UTFMax; cut-- {
		if utf8.RuneStart(data[cut]) {
			if !utf8.FullRune(data[cut:]) {
				return data[:cut]
			}
			break
		}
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
	path := r.resolve(in.Path)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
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
		err = replace(path, data, mode)
	}
	if err != nil {
		return Written{}, fileError(err)
	}
	if info, err = os.Stat(path); err != nil {
		return Written{}, fileError(err)
	}
	return Written{Path: path, Size: info.Size()}, nil
}

func appendTo(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Chmod(mode), f.Close())
}

func replace(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".hatch-write-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err == nil {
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
