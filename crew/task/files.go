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

// The files of a task directory. alive.lock is held by the task's runner for
// as long as it runs, so a task whose state says queued or running and whose
// lock is free lost its runner. state.lock serializes changes of state.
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

// writeFile replaces name in dir atomically, readable by its owner only.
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

// transition sets the task's state to to when it is one of from, and reports
// whether it did. The state file holds the bare word, which hatch's idler
// reads: running there keeps a workspace awake.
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

// lockAlive takes the task's alive lock without waiting. It fails with
// syscall.EWOULDBLOCK while a runner holds it.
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

// alive reports whether a runner holds the task's alive lock.
func alive(dir string) bool {
	f, err := lockAlive(dir)
	if err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	f.Close()
	return false
}

// lockWork waits for the lock of a work directory, so two tasks never run
// in the same directory at once.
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

// readRange reads at most limit bytes of a file: its start, or its end
// without the first partial line.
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

// cappedWriter writes to w until limit bytes, then drops the rest, so a
// runaway agent can't fill the disk while its output is still drained.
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
