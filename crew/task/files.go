package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	metaFile  = "task.json"
	stateFile = "state"
	aliveLock = "alive.lock"
	stateLock = "state.lock"
	pidFile   = "pid"
	locksDir  = ".locks"
)

func promptFile(turn int) string { return "prompt-" + strconv.Itoa(turn) }
func outFile(turn int) string    { return "out-" + strconv.Itoa(turn) + ".jsonl" }
func errFile(turn int) string    { return "err-" + strconv.Itoa(turn) + ".log" }
func exitFile(turn int) string   { return "exit-" + strconv.Itoa(turn) }
func failFile(turn int) string   { return "error-" + strconv.Itoa(turn) }

func writeFile(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

func readState(dir string) (State, error) {
	data, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		return "", err
	}
	return State(strings.TrimSpace(string(data))), nil
}

func transition(dir string, to State, from ...State) (bool, error) {
	f, err := os.OpenFile(filepath.Join(dir, stateLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return false, err
	}
	current, err := readState(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	ok := len(from) == 0
	for _, s := range from {
		ok = ok || s == current
	}
	if !ok {
		return false, nil
	}
	return true, writeFile(dir, stateFile, []byte(to))
}

func lockAlive(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, aliveLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func alive(dir string) bool {
	f, err := lockAlive(dir)
	if err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	f.Close()
	return false
}

func lockWork(stateDir, work string) (*os.File, error) {
	sum := sha256.Sum256([]byte(work))
	dir := filepath.Join(stateDir, locksDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, hex.EncodeToString(sum[:8])+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func readRange(path string, limit int64, tail bool) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	if !tail || info.Size() <= limit {
		data, _ := io.ReadAll(io.LimitReader(f, limit))
		return data
	}
	data := make([]byte, limit)
	n, _ := f.ReadAt(data, info.Size()-limit)
	data = data[:n]
	if i := strings.IndexByte(string(data), '\n'); i >= 0 {
		data = data[i+1:]
	}
	return data
}

type cappedWriter struct {
	w     io.Writer
	limit int64
	n     int64
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	if room := c.limit - c.n; room > 0 {
		chunk := p
		if int64(len(chunk)) > room {
			chunk = chunk[:room]
		}
		n, err := c.w.Write(chunk)
		c.n += int64(n)
		if err != nil {
			return n, err
		}
	}
	return len(p), nil
}
