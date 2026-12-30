package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

const (
	terminalColumns = 120
	terminalRows    = 40
	plainTerminal   = "TERM=dumb"
	lastOutput      = 500 * time.Millisecond
	typingWait      = 5 * time.Second
	terminalPart    = 32 << 10
)

var errNotReading = fmt.Errorf("%w: the command isn't reading its input; press key ctrl-c, or stop it with get_command", ErrInvalid)

type process struct {
	cmd      *exec.Cmd
	session  *session
	terminal *os.File
	copied   chan struct{}
	typing   sync.Mutex
}

func launch(cmd *exec.Cmd, in RunInput, output, stderr *os.File, keep func(*os.File, []byte)) (*process, error) {
	p := &process{cmd: cmd}
	if in.Terminal {
		cmd.Env = append(cmd.Environ(), plainTerminal)
		terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: terminalColumns, Rows: terminalRows})
		if err != nil {
			return nil, errors.Join(err, output.Close())
		}
		p.session = newSession(cmd.Process.Pid)
		p.terminal, p.copied = terminal, make(chan struct{})
		go func() {
			defer close(p.copied)
			defer output.Close()
			part := make([]byte, terminalPart)
			for {
				n, err := terminal.Read(part)
				keep(output, part[:n])
				if err != nil {
					return
				}
			}
		}()
		return p, nil
	}
	defer output.Close()
	cmd.Stdout, cmd.Stderr = output, output
	if stderr != nil {
		defer stderr.Close()
		cmd.Stderr = stderr
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stdin io.WriteCloser
	if in.Stdin != "" {
		var err error
		if stdin, err = cmd.StdinPipe(); err != nil {
			return nil, err
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p.session = newSession(cmd.Process.Pid)
	if stdin != nil {
		go func() {
			defer stdin.Close()
			_, _ = io.WriteString(stdin, in.Stdin)
		}()
	}
	return p, nil
}

func (p *process) wait() (code int) {
	err := p.cmd.Wait()
	if p.copied != nil {
		select {
		case <-p.copied:
		case <-time.After(lastOutput):
		}
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exit.ExitCode()
	case err != nil:
		return -1
	}
	return 0
}

func (p *process) terminate() {
	if p.terminal != nil {
		p.session.signal(syscall.SIGTERM, syscall.SIGHUP)
		return
	}
	p.session.signal(syscall.SIGTERM)
}

func (p *process) kill() { p.session.signal(syscall.SIGKILL) }

func (p *process) close() {
	if p.terminal != nil {
		_ = p.terminal.Close()
	}
}

func (p *process) press(typed string) error {
	if !p.typing.TryLock() {
		return errNotReading
	}
	written := make(chan error, 1)
	go func() {
		defer p.typing.Unlock()
		_, err := io.WriteString(p.terminal, typed)
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			return fmt.Errorf("%w: the command ended before it could be typed into; get_command shows its output: %w", ErrInvalid, err)
		}
		return nil
	case <-time.After(typingWait):
		return errNotReading
	}
}
