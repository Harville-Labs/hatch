package command

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	stopGrace   = 5 * time.Second
	killGrace   = time.Second
	processPoll = 200 * time.Millisecond
	outputPoll  = 50 * time.Millisecond
	quietFor    = 400 * time.Millisecond
)

type job struct {
	store   store
	process *process
	log     *slog.Logger
	calls   int
	leaving bool
	stops   chan State
	ended   chan struct{}
	gone    chan struct{}

	saving  sync.Mutex
	removed bool

	mu      sync.Mutex
	phase   phase
	record  record
	unsaved bool
	shown   int64
}

func finished(s store, old loaded) *job {
	j := &job{store: s, phase: gone, record: old.record, unsaved: old.changed, ended: make(chan struct{}), gone: make(chan struct{})}
	close(j.ended)
	close(j.gone)
	return j
}

func reserved(s store, rec record, log *slog.Logger) *job {
	return &job{store: s, log: log, record: rec, stops: make(chan State), ended: make(chan struct{}), gone: make(chan struct{})}
}

func (j *job) supervise(timeout time.Duration) {
	exited := make(chan int, 1)
	go func() { exited <- j.process.wait() }()
	expiry := time.NewTimer(timeout)
	defer expiry.Stop()
	poll := time.NewTicker(processPoll)
	defer poll.Stop()
	outcome := Exited
	var killAt time.Time
	stop := func(why State) {
		if _, ok := j.advance(stopAsked); ok {
			outcome, killAt = why, time.Now().Add(stopGrace)
		}
	}
	for {
		select {
		case code := <-exited:
			j.finish(outcome, code)
		case <-expiry.C:
			stop(TimedOut)
		case why := <-j.stops:
			stop(why)
		case <-poll.C:
		}
		late := time.Duration(0)
		if !killAt.IsZero() {
			if late = time.Since(killAt); late > 0 {
				j.process.kill()
			} else {
				j.process.terminate()
			}
		}
		if !j.now().commandRuns() && (late > killGrace || !j.process.session.alive()) {
			j.advance(processesEnded)
			j.process.close()
			close(j.gone)
			return
		}
	}
}

func (j *job) now() phase {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.phase
}

func (j *job) advance(e event) (phase, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	to, ok := j.phase.next(e)
	if ok {
		j.phase = to
	}
	return to, ok
}

func (j *job) finish(outcome State, code int) {
	j.mu.Lock()
	j.record.State, j.record.Ended = outcome, time.Now()
	if outcome == Exited {
		j.record.ExitCode = &code
	}
	j.mu.Unlock()
	if err := j.save(); err != nil {
		j.mu.Lock()
		j.record.EndUnsure = true
		j.mu.Unlock()
		j.log.Warn("save how a command ended, which hatch tries again later", "err", err)
	}
	j.advance(commandEnded)
	close(j.ended)
}

func (j *job) save() error {
	j.saving.Lock()
	defer j.saving.Unlock()
	return j.write()
}

func (j *job) keep(output *os.File, data []byte) {
	if _, err := j.store.disk.write(output, data); err != nil {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.unsaved = j.unsaved || !j.record.OutputLost
		j.record.OutputLost = true
	}
}

func (j *job) saveAgain() {
	if !j.isUnsaved() || !j.saving.TryLock() {
		return
	}
	go func() {
		defer j.saving.Unlock()
		_ = j.write()
	}()
}

func (j *job) write() error {
	if j.removed {
		return nil
	}
	rec := j.snapshot()
	err := j.store.save(rec)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.unsaved = err != nil || rec != j.record
	return err
}

func (j *job) remove() error {
	j.saving.Lock()
	defer j.saving.Unlock()
	j.removed = true
	return j.store.remove(j.record.ID)
}

func (j *job) isUnsaved() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.unsaved
}

func (j *job) snapshot() record {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.record
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func (j *job) show(to int64) (before int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	before = j.shown
	j.shown = max(before, to)
	return before
}

func (j *job) stop(ctx context.Context) error {
	select {
	case j.stops <- Stopped:
	case <-j.gone:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-j.gone:
	case <-time.After(2 * stopGrace):
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func (j *job) output() string { return j.file(outputSuffix) }

func (j *job) file(suffix string) string {
	if j.record.NoOutput {
		return ""
	}
	return j.store.path(j.record.ID, suffix)
}

func (j *job) checkSince(since int64) error {
	if since < 0 {
		return fmt.Errorf("%w: since can't be negative", ErrInvalid)
	}
	_, err := after(j.output(), since, 0, false)
	return err
}

func (j *job) outputSize() (int64, error) { return fileSize(j.output()) }

func (j *job) size() int64 {
	output, _ := j.outputSize()
	stderr, _ := fileSize(j.file(stderrSuffix))
	return output + stderr
}

func fileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (j *job) warnings(rec record, s *search) string {
	var all []string
	switch {
	case rec.NoOutput:
		all = append(all, warnNone)
	case rec.OutputLost:
		all = append(all, warnLost)
	case rec.EndUnsure:
		all = append(all, warnUnsure)
	case j.store.spare != nil:
		all = append(all, warnSpare)
	}
	if s != nil && !s.found && s.unread > 0 {
		all = append(all, fmt.Sprintf(warnUnsearched, s.unread, s.next))
	}
	return strings.Join(all, ". ")
}

func waitTime(seconds int) time.Duration {
	return time.Duration(min(max(seconds, 0), MaxWait)) * time.Second
}

func (j *job) await(ctx context.Context, seconds int, arrived func(ended bool) (bool, error)) error {
	timer := time.NewTimer(waitTime(seconds))
	defer timer.Stop()
	var look <-chan time.Time
	if arrived != nil {
		ticker := time.NewTicker(outputPoll)
		defer ticker.Stop()
		look = ticker.C
	}
	for {
		ended := isClosed(j.ended)
		if arrived != nil {
			if done, err := arrived(ended); done || err != nil {
				return err
			}
		}
		if ended {
			return nil
		}
		select {
		case <-j.ended:
		case <-look:
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (j *job) awaitMatch(ctx context.Context, seconds int, re *regexp.Regexp, from int64) (*search, error) {
	s := &search{re: re, next: from, until: time.Now().Add(max(waitTime(seconds), searchLeast))}
	err := j.await(ctx, seconds, func(ended bool) (bool, error) { return s.read(ctx, j.output(), ended) })
	return s, err
}

func (j *job) awaitOutput(ctx context.Context, seconds int, from int64) error {
	return j.await(ctx, seconds, func(ended bool) (bool, error) {
		out, err := after(j.output(), from, answerBudget, ended)
		return out.text != "", err
	})
}

func (j *job) awaitQuiet(ctx context.Context, seconds int, from int64) error {
	last, at := from, time.Now()
	return j.await(ctx, seconds, func(bool) (bool, error) {
		size, err := j.outputSize()
		if size != last {
			last, at = size, time.Now()
		}
		return size > from && time.Since(at) > quietFor, err
	})
}

func (j *job) view(since *int64, s *search) (View, error) {
	ended := isClosed(j.ended)
	rec := j.snapshot()
	v := View{ID: rec.ID, State: rec.State, ExitCode: rec.ExitCode, OutputFile: j.output(), Seconds: rec.seconds(time.Now())}
	if s != nil {
		v.Matched = &s.found
	}
	budget := answerBudget
	if rec.SeparateStderr {
		budget -= stderrBudget
		v.StderrFile = j.file(stderrSuffix)
		stderr, err := startAndEnd(v.StderrFile, stderrBudget, ended)
		if err != nil {
			return View{}, fmt.Errorf("read stderr: %w", err)
		}
		v.Stderr, v.StderrOmitted = stderr.text, stderr.omitted
	}
	var out part
	var err error
	if since != nil {
		out, err = after(v.OutputFile, *since, budget, ended)
	} else {
		out, err = startAndEnd(v.OutputFile, budget, ended)
	}
	v.Warning = j.warnings(j.snapshot(), s)
	v.Output, v.Omitted, v.NextOffset, v.Remaining = out.text, out.omitted, &out.next, out.remaining
	j.show(out.next)
	return v.valid(), err
}
