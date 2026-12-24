package command

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	keptCommands = 50
	maxRunning   = 32
	stopGrace    = 5 * time.Second
	groupPoll    = 200 * time.Millisecond
)

// Runner runs commands and keeps each one's output in Dir, which holds nothing
// else. It forgets them when its process ends, as their processes do.
type Runner struct {
	Home string
	Dir  string
	// Shell builds the process that runs args in the workspace's environment.
	Shell func(args []string) *exec.Cmd

	mu   sync.Mutex
	jobs []*job
}

type job struct {
	id                                    string
	file                                  string
	cmd                                   *exec.Cmd
	started                               time.Time
	commandEnded, groupKilled, groupEnded chan struct{}

	mu       sync.Mutex
	stopping bool
	why      State
	state    State
	code     int
	ended    time.Time
}

func (r *Runner) Run(ctx context.Context, in RunInput) (View, error) {
	timeout := DefaultTimeout
	if in.Timeout != "" {
		d, err := time.ParseDuration(in.Timeout)
		if err != nil || d <= 0 || d > MaxTimeout {
			return View{}, fmt.Errorf("%w: timeout must be a Go duration up to %s, such as 10m", ErrInvalid, MaxTimeout)
		}
		timeout = d
	}
	if strings.TrimSpace(in.Command) == "" || len(in.Command) > MaxCommand || strings.ContainsRune(in.Command, 0) {
		return View{}, fmt.Errorf("%w: command must hold a shell command of at most %d KiB", ErrInvalid, MaxCommand>>10)
	}
	dir := r.resolve(in.Directory)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return View{}, fmt.Errorf("%w: directory %s doesn't exist in the workspace", ErrInvalid, dir)
	}
	j, err := r.start(in.Command, dir, timeout)
	if err != nil {
		return View{}, err
	}
	wait := DefaultWait
	if in.Wait != nil {
		wait = *in.Wait
	}
	return j.await(ctx, wait)
}

func (r *Runner) Get(ctx context.Context, id string, wait int) (View, error) {
	j, err := r.find(id)
	if err != nil {
		return View{}, err
	}
	return j.await(ctx, wait)
}

func (r *Runner) Stop(ctx context.Context, id string) (View, error) {
	j, err := r.find(id)
	if err != nil {
		return View{}, err
	}
	j.stop(Stopped)
	select {
	case <-j.groupEnded:
	case <-time.After(2 * stopGrace):
	case <-ctx.Done():
		return View{}, ctx.Err()
	}
	return j.view()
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
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.id == id {
			return j, nil
		}
	}
	return nil, ErrNotFound
}

func (r *Runner) start(command, dir string, timeout time.Duration) (*job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.makeRoom(); err != nil {
		return nil, err
	}
	if len(r.jobs) == 0 {
		if err := os.RemoveAll(r.Dir); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return nil, err
	}
	id := "c" + strings.ToLower(rand.Text()[:12])
	file := filepath.Join(r.Dir, id+".log")
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	cmd := r.Shell([]string{"bash", "-c", command})
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, os.Remove(file))
	}
	j := &job{id: id, file: file, cmd: cmd, started: time.Now(), commandEnded: make(chan struct{}), groupKilled: make(chan struct{}), groupEnded: make(chan struct{}), state: Running}
	r.jobs = append(r.jobs, j)
	expiry := time.AfterFunc(timeout, func() { j.stop(TimedOut) })
	go func() {
		defer expiry.Stop()
		j.finish(cmd.Wait())
		j.awaitGroupGoneOrKilled()
		close(j.groupEnded)
	}()
	return j, nil
}

func (r *Runner) makeRoom() error {
	running := 0
	for _, j := range r.jobs {
		if j.alive() {
			running++
		}
	}
	if running >= maxRunning {
		return fmt.Errorf("%w: %d commands already run here; stop one or wait for it", ErrInvalid, running)
	}
	for i := 0; len(r.jobs) >= keptCommands && i < len(r.jobs); {
		if r.jobs[i].alive() {
			i++
			continue
		}
		if err := os.Remove(r.jobs[i].file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		r.jobs = append(r.jobs[:i:i], r.jobs[i+1:]...)
	}
	return nil
}

func (j *job) alive() bool {
	select {
	case <-j.groupEnded:
		return false
	default:
		return true
	}
}

func (j *job) stop(why State) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.stopping || !j.alive() {
		return
	}
	j.stopping = true
	if j.state == Running {
		j.why = why
	}
	_ = syscall.Kill(-j.cmd.Process.Pid, syscall.SIGTERM)
	time.AfterFunc(stopGrace, func() {
		if j.alive() {
			_ = syscall.Kill(-j.cmd.Process.Pid, syscall.SIGKILL)
			close(j.groupKilled)
		}
	})
}

func (j *job) awaitGroupGoneOrKilled() {
	for syscall.Kill(-j.cmd.Process.Pid, 0) == nil {
		select {
		case <-j.groupKilled:
			return
		case <-time.After(groupPoll):
		}
	}
}

func (j *job) finish(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.ended, j.state = time.Now(), Exited
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		j.code = exit.ExitCode()
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			j.code = 128 + int(status.Signal())
		}
	} else if err != nil {
		j.code = -1
	}
	if j.why != "" {
		j.state = j.why
	}
	close(j.commandEnded)
}

func (j *job) await(ctx context.Context, seconds int) (View, error) {
	timer := time.NewTimer(time.Duration(min(max(seconds, 0), MaxWait)) * time.Second)
	defer timer.Stop()
	select {
	case <-j.commandEnded:
	case <-timer.C:
	case <-ctx.Done():
		return View{}, ctx.Err()
	}
	return j.view()
}

func (j *job) view() (View, error) {
	j.mu.Lock()
	v := View{ID: j.id, State: j.state, OutputFile: j.file}
	ended := j.ended
	if j.state == Running {
		ended = time.Now()
	}
	v.Seconds = int(ended.Sub(j.started).Seconds())
	if j.state == Exited {
		code := j.code
		v.ExitCode = &code
	}
	j.mu.Unlock()
	var err error
	v.Output, v.Omitted, err = excerpt(j.file)
	return v, err
}

func excerpt(file string) (string, int64, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if info.Size() <= headOutput+tailOutput {
		all, err := io.ReadAll(io.LimitReader(f, headOutput+tailOutput))
		return strings.ToValidUTF8(string(all), "\uFFFD"), 0, err
	}
	head, tail := make([]byte, headOutput), make([]byte, tailOutput)
	if _, err := io.ReadFull(f, head); err != nil {
		return "", 0, err
	}
	if _, err := f.ReadAt(tail, info.Size()-tailOutput); err != nil && !errors.Is(err, io.EOF) {
		return "", 0, err
	}
	omitted := info.Size() - headOutput - tailOutput
	return strings.ToValidUTF8(fmt.Sprintf("%s\n[%d bytes left out]\n%s", head, omitted, tail), "\uFFFD"), omitted, nil
}
