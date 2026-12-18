package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Harville-Labs/hatch/crew/harness"
)

const (
	maxOut      = 32 << 20
	maxErr      = 1 << 20
	readTail    = 2 << 20
	listTail    = 256 << 10
	readHead    = 256 << 10
	cancelGrace = 5 * time.Second
	gitTimeout  = 5 * time.Second
)

// Store keeps tasks under Dir and runs them in Work. Launch makes the command
// that runs one turn of a task detached: `crew run-task`, as Runner.Run
// does. Store gives it the task's alive lock as file descriptor 3 and its own
// session.
type Store struct {
	Dir    string
	Work   string
	Launch func(id ID) *exec.Cmd
	Now    func() time.Time
}

type meta struct {
	ID      ID        `json:"id"`
	Harness string    `json:"harness"`
	Dir     string    `json:"dir"`
	Repo    string    `json:"repo,omitempty"`
	Branch  string    `json:"branch,omitempty"`
	Created time.Time `json:"created"`
	Turns   int       `json:"turns"`
}

func (s *Store) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Store) taskDir(id ID) string { return filepath.Join(s.Dir, string(id)) }

func (s *Store) Start(ctx context.Context, in StartInput) (View, error) {
	st, err := ParseStart(in, harness.Names())
	if err != nil {
		return View{}, err
	}
	m := meta{ID: NewID(), Harness: st.Harness, Dir: s.Work, Repo: st.Repo, Branch: st.Branch, Created: s.now().UTC(), Turns: 1}
	if st.Dir != "" {
		m.Dir = filepath.Join(s.Work, st.Dir)
	}
	if err := os.MkdirAll(s.Work, 0o755); err != nil {
		return View{}, fmt.Errorf("make the work directory %s: %w", s.Work, err)
	}
	dir := s.taskDir(m.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return View{}, fmt.Errorf("make the task directory %s: %w", dir, err)
	}
	if err := s.queue(m, st.Prompt); err != nil {
		return View{}, err
	}
	s.prune()
	return s.view(ctx, m.ID, readTail)
}

func (s *Store) queue(m meta, prompt string) error {
	dir := s.taskDir(m.ID)
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := writeFile(dir, metaFile, data); err != nil {
		return err
	}
	if err := writeFile(dir, promptFile(m.Turns), []byte(prompt)); err != nil {
		return err
	}
	if _, err := transition(dir, Queued); err != nil {
		return err
	}
	if err := s.launch(m.ID); err != nil {
		_ = writeFile(dir, failFile(m.Turns), []byte("crew couldn't start the task's runner: "+err.Error()))
		_, _ = transition(dir, Failed, Queued)
		return fmt.Errorf("start the runner of task %s: %w", m.ID, err)
	}
	return nil
}

// launch starts the runner holding the task's alive lock, in a session of its
// own so it outlives this process and cancel can signal its process group.
func (s *Store) launch(id ID) error {
	dir := s.taskDir(id)
	lock, err := lockAlive(dir)
	if err != nil {
		return fmt.Errorf("take the alive lock: %w", err)
	}
	defer lock.Close()
	log, err := os.OpenFile(filepath.Join(dir, "runner.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := s.Launch(id)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, log, log
	cmd.ExtraFiles = []*os.File{lock}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (s *Store) load(id ID) (meta, error) {
	var m meta
	data, err := os.ReadFile(filepath.Join(s.taskDir(id), metaFile))
	if errors.Is(err, os.ErrNotExist) {
		return m, fmt.Errorf("task %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return m, fmt.Errorf("task %s: %w: %w", id, ErrUnavailable, err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("task %s: %w: %w", id, ErrUnavailable, err)
	}
	return m, nil
}

// Get answers the task, after waiting up to in.Wait seconds for its turn to
// end.
func (s *Store) Get(ctx context.Context, in GetInput) (View, error) {
	id, err := ParseID(in.ID)
	if err != nil {
		return View{}, err
	}
	deadline := time.Now().Add(min(time.Duration(max(in.Wait, 0))*time.Second, MaxWait))
	for {
		v, err := s.view(ctx, id, readTail)
		if err != nil || v.State.Done() || !time.Now().Before(deadline) {
			return v, err
		}
		select {
		case <-ctx.Done():
			return v, nil
		case <-time.After(time.Second):
		}
	}
}

func (s *Store) view(ctx context.Context, id ID, tail int64) (View, error) {
	m, err := s.load(id)
	if err != nil {
		return View{}, err
	}
	dir := s.taskDir(id)
	state, err := s.reconcile(dir, m.Turns)
	if err != nil {
		return View{}, fmt.Errorf("task %s: %w: %w", id, ErrUnavailable, err)
	}
	h, err := harness.Named(m.Harness)
	if err != nil {
		return View{}, err
	}
	out := filepath.Join(dir, outFile(m.Turns))
	turn := ReadTurn(h, readRange(out, tail, true))
	v := View{
		ID: string(id), Harness: m.Harness, State: state, Created: m.Created, Updated: modified(dir, m.Turns, m.Created),
		Dir: m.Dir, Repo: m.Repo, Branch: m.Branch, Turns: m.Turns, Progress: turn.Progress,
		PullRequests: PullRequests(append(turn.Texts, turn.Answer)...),
	}
	if state == Succeeded || state == Failed {
		v.Answer = turn.Answer
	}
	if state == Failed {
		v.Error = s.failure(dir, m.Turns, turn)
		if v.Error == turn.Answer {
			v.Answer = ""
		}
	}
	if tail == readTail {
		v.Git = gitState(ctx, m.Dir)
	}
	return v, nil
}

// reconcile answers the task's state, and fails a queued or running task
// whose runner is gone, as after the machine restarted.
func (s *Store) reconcile(dir string, turn int) (State, error) {
	state, err := readState(dir)
	if err != nil || state.Done() || alive(dir) {
		return state, err
	}
	_ = writeFile(dir, failFile(turn), []byte("the task's runner stopped before the task finished; the machine may have restarted. send_task_message continues the session"))
	if _, err := transition(dir, Failed, Queued, Running); err != nil {
		return "", err
	}
	return readState(dir)
}

// Reconcile fails every task whose runner is gone. Run it when the machine
// starts, so a task cut off by a restart doesn't read as running.
func (s *Store) Reconcile() error {
	ids, err := s.ids()
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if m, err := s.load(id); err == nil {
			_, err = s.reconcile(s.taskDir(id), m.Turns)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Store) failure(dir string, turn int, t Turn) string {
	if data := readRange(filepath.Join(dir, failFile(turn)), MaxError, false); len(data) > 0 {
		return Clean(string(data), MaxError)
	}
	if t.Error != "" {
		return t.Error
	}
	stderr := Clean(string(readRange(filepath.Join(dir, errFile(turn)), MaxError, true)), MaxError)
	code := strings.TrimSpace(string(readRange(filepath.Join(dir, exitFile(turn)), 16, false)))
	switch {
	case stderr != "":
		return stderr
	case code != "":
		return "the agent exited with code " + code + " and printed no error"
	}
	return "the agent stopped without a result"
}

func modified(dir string, turn int, created time.Time) time.Time {
	latest := created
	for _, name := range []string{stateFile, outFile(turn)} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime().UTC()
		}
	}
	return latest
}

func gitState(ctx context.Context, dir string) *Git {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	run := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0")
		out, _ := cmd.Output()
		return Clean(string(out), MaxGit)
	}
	status := run("status", "--short", "--branch")
	if status == "" {
		return nil
	}
	return &Git{Status: status, DiffStat: run("diff", "--stat", "HEAD")}
}

func (s *Store) ids() ([]ID, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []ID
	for _, e := range entries {
		if id, err := ParseID(e.Name()); err == nil && e.IsDir() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// List answers every task, newest first.
func (s *Store) List(ctx context.Context, in ListInput) (List, error) {
	if in.Workspace != "" {
		return List{}, ErrWorkspace
	}
	ids, err := s.ids()
	if err != nil {
		return List{}, err
	}
	out := List{Tasks: []Summary{}}
	for _, id := range ids {
		if v, err := s.view(ctx, id, listTail); err == nil {
			out.Tasks = append(out.Tasks, Summarize(v))
		}
	}
	slices.SortFunc(out.Tasks, func(a, b Summary) int { return b.Created.Compare(a.Created) })
	return out, nil
}

// prune deletes the oldest finished tasks past Keep.
func (s *Store) prune() {
	ids, err := s.ids()
	if err != nil || len(ids) <= Keep {
		return
	}
	type aged struct {
		id      ID
		created time.Time
		done    bool
	}
	var all []aged
	for _, id := range ids {
		m, err := s.load(id)
		state, _ := readState(s.taskDir(id))
		all = append(all, aged{id: id, created: m.Created, done: err != nil || state.Done()})
	}
	slices.SortFunc(all, func(a, b aged) int { return b.created.Compare(a.created) })
	for _, a := range all[Keep:] {
		if a.done {
			_ = os.RemoveAll(s.taskDir(a.id))
		}
	}
}

// Send runs a follow-up prompt in the task's agent session.
func (s *Store) Send(ctx context.Context, in SendInput) (View, error) {
	id, err := ParseID(in.ID)
	if err != nil {
		return View{}, err
	}
	if err := ParsePrompt(in.Prompt); err != nil {
		return View{}, err
	}
	m, err := s.load(id)
	if err != nil {
		return View{}, err
	}
	dir := s.taskDir(id)
	state, err := s.reconcile(dir, m.Turns)
	if err != nil {
		return View{}, err
	}
	if !state.Done() {
		return View{}, fmt.Errorf("task %s: %w", id, ErrBusy)
	}
	h, err := harness.Named(m.Harness)
	if err != nil {
		return View{}, err
	}
	if Session(h, dir, m.Turns) == "" {
		return View{}, fmt.Errorf("task %s: %w", id, ErrNoSession)
	}
	m.Turns++
	if err := s.queue(m, in.Prompt); err != nil {
		return View{}, err
	}
	return s.view(ctx, id, readTail)
}

// Session finds the agent's session in the task's turns up to turn, latest
// first.
func Session(h harness.Harness, dir string, turn int) string {
	for n := turn; n >= 1; n-- {
		if t := ReadTurn(h, readRange(filepath.Join(dir, outFile(n)), readHead, false)); t.Session != "" {
			return t.Session
		}
	}
	return ""
}

// Cancel stops the task: it is cancelled at once, and its runner and agent
// get SIGTERM, then SIGKILL after five seconds.
func (s *Store) Cancel(ctx context.Context, in IDInput) (View, error) {
	id, err := ParseID(in.ID)
	if err != nil {
		return View{}, err
	}
	if _, err := s.load(id); err != nil {
		return View{}, err
	}
	dir := s.taskDir(id)
	if ok, err := transition(dir, Cancelled, Queued, Running); err != nil || !ok {
		return s.view(ctx, id, readTail)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(readRange(filepath.Join(dir, pidFile), 16, false))))
	if err == nil && pid > 1 && alive(dir) {
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		deadline := time.Now().Add(cancelGrace)
		for alive(dir) && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		if alive(dir) {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	}
	return s.view(ctx, id, readTail)
}
