package task

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Harville-Labs/hatch/crew/harness"
)

// ErrStarted refuses to hold a task that already ran.
var ErrStarted = errors.New("the task already started")

// Held is a task queued under an id chosen by whoever asked for it. Dir is
// where its agent works, under the store's work directory.
type Held struct {
	ID      ID
	Harness string
	Prompt  string
	Dir     string
}

// Hold is a queued task that waits for Start or Fail.
type Hold struct {
	store *Store
	id    ID
	lock  *os.File
}

// Hold queues a task without starting its agent. A task whose hold a restart
// cut off can be held again; one that ran answers ErrStarted.
func (s *Store) Hold(in Held) (*Hold, error) {
	if _, err := ParseID(string(in.ID)); err != nil {
		return nil, err
	}
	if _, err := harness.Named(in.Harness); err != nil {
		return nil, err
	}
	if err := ParsePrompt(in.Prompt); err != nil {
		return nil, err
	}
	if in.Dir != "" && !filepath.IsLocal(in.Dir) {
		return nil, fmt.Errorf("directory %q isn't under the work directory", in.Dir)
	}
	dir := s.taskDir(in.ID)
	state, err := readState(dir)
	if m, merr := s.load(in.ID); err == nil && merr == nil && (state != Queued || m.Turns > 1) {
		return nil, fmt.Errorf("task %s: %w", in.ID, ErrStarted)
	}
	if err := errors.Join(os.MkdirAll(s.Work, 0o755), os.MkdirAll(dir, 0o700)); err != nil {
		return nil, err
	}
	lock, err := lockAlive(dir)
	if err != nil {
		return nil, fmt.Errorf("take the alive lock of task %s: %w", in.ID, err)
	}
	m := meta{ID: in.ID, Harness: in.Harness, Dir: filepath.Join(s.Work, in.Dir), Created: s.now().UTC(), Turns: 1}
	if err := s.record(m, in.Prompt); err != nil {
		lock.Close()
		return nil, err
	}
	return &Hold{store: s, id: in.ID, lock: lock}, nil
}

// Start runs the task's agent, unless the task was cancelled meanwhile.
func (h *Hold) Start() error {
	return h.store.launchLocked(h.id, h.lock)
}

// Fail ends the task without running its agent.
func (h *Hold) Fail(reason string) error {
	defer h.lock.Close()
	dir := h.store.taskDir(h.id)
	if err := writeFile(dir, failFile(1), []byte(Clean(reason, MaxError))); err != nil {
		return err
	}
	_, err := transition(dir, Failed, Queued)
	return err
}
