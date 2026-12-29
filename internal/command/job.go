package command

import (
	"context"
	"fmt"
	"os"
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

// job is a command and its record. supervise alone moves it on. It asks again
// once a stopped command ended, for a process that started as it was asked.
type job struct {
	store   store
	process *process
	stops   chan State
	ended   chan struct{}
	gone    chan struct{}

	mu     sync.Mutex
	phase  phase
	record record
}

func finished(s store, rec record) *job {
	j := &job{store: s, phase: gone, record: rec, ended: make(chan struct{}), gone: make(chan struct{})}
	close(j.ended)
	close(j.gone)
	return j
}

func supervised(s store, rec record, p *process, timeout time.Duration) *job {
	j := &job{store: s, process: p, phase: running, record: rec, stops: make(chan State), ended: make(chan struct{}), gone: make(chan struct{})}
	go j.supervise(timeout)
	return j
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
			j.process.terminate()
		}
	}
	for {
		select {
		case code := <-exited:
			j.finish(outcome, code)
			if outcome != Exited {
				j.process.terminate()
			}
		case <-expiry.C:
			stop(TimedOut)
		case why := <-j.stops:
			stop(why)
		case <-poll.C:
		}
		late := time.Duration(0)
		if !killAt.IsZero() {
			late = time.Since(killAt)
		}
		if late > 0 {
			j.process.kill()
		}
		if !j.now().commandRuns() && (late > killGrace || !j.process.session().alive()) {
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
	rec := j.record
	j.mu.Unlock()
	_ = j.store.save(rec)
	j.advance(commandEnded)
	close(j.ended)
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

func (j *job) output() string { return j.store.path(j.record.ID, outputSuffix) }

func (j *job) outputSize() (int64, error) {
	info, err := os.Stat(j.output())
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// await returns once the command ended, seconds passed, or arrived is true.
func (j *job) await(ctx context.Context, seconds int, arrived func(ended bool) (bool, error)) error {
	timer := time.NewTimer(time.Duration(min(max(seconds, 0), MaxWait)) * time.Second)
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

func (j *job) awaitMatch(ctx context.Context, seconds int, pattern string, from int64) (*bool, error) {
	re, err := compile(pattern)
	if err != nil {
		return nil, err
	}
	s := &search{re: re, next: from}
	err = j.await(ctx, seconds, func(ended bool) (bool, error) { return s.read(ctx, j.output(), ended) })
	return &s.found, err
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

func (j *job) view(since *int64, matched *bool) (View, error) {
	ended := isClosed(j.ended)
	rec := j.snapshot()
	v := View{ID: rec.ID, State: rec.State, ExitCode: rec.ExitCode, Matched: matched, OutputFile: j.output(), Seconds: rec.seconds(time.Now())}
	budget := answerBudget
	if rec.SeparateStderr {
		budget -= stderrBudget
		v.StderrFile = j.store.path(rec.ID, stderrSuffix)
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
	v.Output, v.Omitted, v.NextOffset, v.Remaining = out.text, out.omitted, &out.next, out.remaining
	return v.valid(), err
}
