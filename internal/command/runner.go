package command

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxRunning = 32

// Runner runs commands and keeps the latest ones' output and records in Dir,
// which holds nothing else. They outlive its process, but a command that still
// ran then doesn't.
type Runner struct {
	Home string
	Dir  string
	// Shell builds the process that runs args in the workspace's environment.
	Shell func(args []string) *exec.Cmd

	files sync.Mutex

	mu     sync.Mutex
	loaded bool
	jobs   []*job
}

func (r *Runner) Run(ctx context.Context, in RunInput) (View, error) {
	timeout, re, err := in.check()
	if err != nil {
		return View{}, err
	}
	in.Directory = r.resolve(in.Directory)
	if info, err := os.Stat(in.Directory); err != nil || !info.IsDir() {
		return View{}, fmt.Errorf("%w: directory %s doesn't exist in the workspace", ErrInvalid, in.Directory)
	}
	j, err := r.start(in, timeout)
	if err != nil {
		return View{}, err
	}
	wait := DefaultWait
	if in.Wait != nil {
		wait = *in.Wait
	}
	if re == nil {
		if err := j.await(ctx, wait, nil); err != nil {
			return View{}, err
		}
		return j.view(nil, nil)
	}
	s, err := j.awaitMatch(ctx, wait, re, 0)
	if err != nil {
		return View{}, err
	}
	return j.view(nil, s)
}

func (in RunInput) check() (time.Duration, *regexp.Regexp, error) {
	timeout := DefaultTimeout
	if in.Timeout != "" {
		d, err := time.ParseDuration(in.Timeout)
		if err != nil || d <= 0 || d > MaxTimeout {
			return 0, nil, fmt.Errorf("%w: timeout must be a Go duration up to %s, such as 10m", ErrInvalid, MaxTimeout)
		}
		timeout = d
	}
	switch {
	case strings.TrimSpace(in.Command) == "" || len(in.Command) > MaxCommand || strings.ContainsRune(in.Command, 0):
		return 0, nil, fmt.Errorf("%w: command must hold a shell command of at most %d KiB", ErrInvalid, MaxCommand>>10)
	case len(in.Stdin) > MaxContent:
		return 0, nil, fmt.Errorf("%w: stdin holds at most %d KiB; put more in a file with write_file and read it with <", ErrInvalid, MaxContent>>10)
	case in.Terminal && in.Stdin != "":
		return 0, nil, fmt.Errorf("%w: a command with a terminal takes no stdin; type into it with send_input", ErrInvalid)
	case in.Terminal && in.SeparateStderr:
		return 0, nil, fmt.Errorf("%w: a terminal shows stdout and stderr together; leave out terminal or separateStderr", ErrInvalid)
	}
	re, err := compile(in.WaitFor)
	return timeout, re, err
}

func (r *Runner) Get(ctx context.Context, id string, wait int) (View, error) {
	return r.Follow(ctx, id, Follow{Wait: wait})
}

func (r *Runner) Stop(ctx context.Context, id string) (View, error) {
	return r.Follow(ctx, id, Follow{Stop: true})
}

func (r *Runner) Follow(ctx context.Context, id string, in Follow) (View, error) {
	re, err := compile(in.WaitFor)
	if err != nil {
		return View{}, err
	}
	j, err := r.find(id)
	if err != nil {
		return View{}, err
	}
	from := int64(0)
	if in.Since != nil {
		from = *in.Since
		if err := j.checkSince(from); err != nil {
			return View{}, err
		}
	}
	if in.Stop {
		if err := j.stop(ctx); err != nil {
			return View{}, err
		}
	}
	var s *search
	switch {
	case re != nil:
		s, err = j.awaitMatch(ctx, in.Wait, re, from)
	case in.Since != nil:
		err = j.awaitOutput(ctx, in.Wait, from)
	default:
		err = j.await(ctx, in.Wait, nil)
	}
	if err != nil {
		return View{}, err
	}
	return j.view(in.Since, s)
}

// Type types into a command's terminal and answers what it printed since, or
// what came after in.Since. It waits only for output that follows the typing.
func (r *Runner) Type(ctx context.Context, id string, in TypeInput) (View, error) {
	typed, err := keystrokes(in)
	if err != nil {
		return View{}, err
	}
	re, err := compile(in.WaitFor)
	if err != nil {
		return View{}, err
	}
	j, err := r.find(id)
	if err != nil {
		return View{}, err
	}
	rec := j.snapshot()
	if !rec.Terminal {
		return View{}, fmt.Errorf("%w: this command has no terminal to type into; run it again with terminal, or give its input as stdin", ErrInvalid)
	}
	if !j.now().commandRuns() {
		return View{}, fmt.Errorf("%w: this command is over (%s); get_command shows its output, and run_command with terminal starts it again", ErrInvalid, rec.State)
	}
	if in.Since != nil {
		if err := j.checkSince(*in.Since); err != nil {
			return View{}, err
		}
	}
	size, err := j.outputSize()
	if err != nil {
		return View{}, err
	}
	shown := j.show(0)
	from, err := boundary(j.output(), shown, size)
	if err != nil {
		return View{}, err
	}
	if err := j.process.press(typed); err != nil {
		return View{}, err
	}
	wait := DefaultTyping
	if re != nil {
		wait = DefaultWait
	}
	if in.Wait != nil {
		wait = *in.Wait
	}
	var s *search
	if re != nil {
		s, err = j.awaitMatch(ctx, wait, re, from)
	} else {
		err = j.awaitQuiet(ctx, wait, size)
	}
	if err != nil {
		return View{}, err
	}
	if in.Since != nil {
		return j.view(in.Since, s)
	}
	v, err := j.view(&from, s)
	if from > shown {
		v.Earlier, v.EarlierOffset = from-shown, &shown
	}
	return v, err
}

// List answers the commands hatch still keeps, newest first.
func (r *Runner) List() (Listing, error) {
	jobs, err := r.all()
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Commands: []Summary{}}
	for _, j := range slices.Backward(jobs) {
		rec := j.snapshot()
		out.Commands = append(out.Commands, Summary{ID: rec.ID, Command: rec.Command, Directory: rec.Directory, State: rec.State, ExitCode: rec.ExitCode,
			Terminal: rec.Terminal, StartedAt: rec.Started.UTC().Truncate(time.Second), Seconds: rec.seconds(time.Now())})
	}
	return out.Clean(), nil
}

func (r *Runner) resolve(path string) string {
	if path == "~" {
		path = ""
	}
	path = strings.TrimPrefix(path, "~/")
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(r.Home, path)
}

func (r *Runner) find(id string) (*job, error) {
	jobs, err := r.all()
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if j.record.ID == id {
			return j, nil
		}
	}
	return nil, ErrNotFound
}

func (r *Runner) all() ([]*job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.load()
	return slices.Clone(r.jobs), err
}

func (r *Runner) load() error {
	if r.loaded {
		return nil
	}
	s := store{dir: r.Dir}
	records, err := s.load()
	if err != nil {
		return fmt.Errorf("read the commands that ran before: %w", err)
	}
	for _, rec := range records {
		r.jobs = append(r.jobs, finished(s, rec))
	}
	r.loaded = true
	return nil
}

func (r *Runner) start(in RunInput, timeout time.Duration) (*job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.load(); err != nil {
		return nil, err
	}
	if err := r.makeRoom(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return nil, err
	}
	s := store{dir: r.Dir}
	rec := record{ID: "c" + strings.ToLower(rand.Text()[:12]), Command: in.Command, Directory: in.Directory, Terminal: in.Terminal, SeparateStderr: in.SeparateStderr, State: Running, Started: time.Now()}
	p, err := r.launch(s, rec, in)
	if err != nil {
		return nil, errors.Join(err, s.remove(rec.ID))
	}
	j := supervised(s, rec, p, timeout)
	r.jobs = append(r.jobs, j)
	return j, nil
}

func (r *Runner) launch(s store, rec record, in RunInput) (*process, error) {
	if err := s.save(rec); err != nil {
		return nil, err
	}
	output, err := createLog(s.path(rec.ID, outputSuffix))
	if err != nil {
		return nil, err
	}
	var stderr *os.File
	if in.SeparateStderr {
		if stderr, err = createLog(s.path(rec.ID, stderrSuffix)); err != nil {
			return nil, errors.Join(err, output.Close())
		}
	}
	cmd := r.Shell([]string{"bash", "-c", in.Command})
	cmd.Dir = in.Directory
	return launch(cmd, in, output, stderr)
}

func createLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
}

func (r *Runner) makeRoom() error {
	alive := 0
	for _, j := range r.jobs {
		if !isClosed(j.gone) {
			alive++
		}
	}
	if alive >= maxRunning {
		return fmt.Errorf("%w: %d commands already run here; stop one or wait for it", ErrInvalid, alive)
	}
	for i := 0; len(r.jobs) >= Kept && i < len(r.jobs); {
		if !isClosed(r.jobs[i].gone) {
			i++
			continue
		}
		if err := (store{dir: r.Dir}).remove(r.jobs[i].record.ID); err != nil {
			return err
		}
		r.jobs = append(r.jobs[:i:i], r.jobs[i+1:]...)
	}
	return nil
}
