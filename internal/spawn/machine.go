package spawn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Harville-Labs/hatch/crew/harness"
	"github.com/Harville-Labs/hatch/crew/task"
)

const readyPoll = time.Second

// Machine carries out the order in Dir. State is where the workspace's
// supervisors write how the clone and each harness's install went, and Shell
// builds a process with the user's environment. Clones says that the
// workspace clones a repository first.
type Machine struct {
	Dir    string
	Home   string
	State  fs.FS
	Clones bool
	Tasks  *task.Store
	Shell  func(ctx context.Context, args []string) *exec.Cmd
}

// Hold queues the order's task, so that it can be read before the machine is
// ready for it. It answers nil when there is no order or its task already ran.
func (m Machine) Hold() (func(context.Context) error, error) {
	data, err := os.ReadFile(filepath.Join(m.Dir, OrderKey))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var o Order
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, fmt.Errorf("read the spawn order: %w", err)
	}
	hold, err := m.Tasks.Hold(task.Held{ID: o.Task, Harness: o.Harness, Prompt: o.Prompt, Dir: o.Dir})
	if errors.Is(err, task.ErrStarted) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		if err := m.prepare(ctx, o); err != nil {
			return errors.Join(err, hold.Fail("the machine couldn't get ready: "+err.Error()))
		}
		return hold.Start()
	}, nil
}

func (m Machine) prepare(ctx context.Context, o Order) error {
	if m.Clones {
		if err := m.await(ctx, func() (bool, error) {
			switch m.state("setup.state") {
			case "ready":
				return true, nil
			case "clone-failed":
				return false, errors.New("cloning the repository failed; git_logins tells whether GitHub or GitLab is linked, and ~/.local/state/hatch/setup.log says more")
			}
			return false, nil
		}); err != nil {
			return err
		}
	}
	cmd := m.Shell(ctx, []string{"bash", "-c", common + prepare, "hatch-spawn",
		filepath.Join(m.Tasks.Work, o.Dir), o.Start, filepath.Join(m.Dir, BundleKey), o.Branch, o.Setup})
	if out, err := run(cmd); err != nil {
		return fmt.Errorf("%w: %s", err, tail(out))
	}
	h, err := harness.Named(o.Harness)
	if err != nil {
		return err
	}
	return m.await(ctx, func() (bool, error) {
		if _, err := task.Find(h, m.Home); err == nil {
			return true, nil
		}
		if m.state("remote-control-"+h.Name+".state") == "install-failed" {
			return false, fmt.Errorf("%s couldn't be installed; ~/.local/state/hatch/remote-control-%s.log says why", h.CLI, h.Name)
		}
		return false, nil
	})
}

func run(cmd *exec.Cmd) (string, error) {
	log, err := os.CreateTemp("", "hatch-spawn-*.log")
	if err != nil {
		return "", err
	}
	defer os.Remove(log.Name())
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err = cmd.Run()
	out, rerr := os.ReadFile(log.Name())
	return string(out), errors.Join(err, rerr)
}

func (m Machine) await(ctx context.Context, ready func() (bool, error)) error {
	for {
		if ok, err := ready(); ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(readyPoll):
		}
	}
}

func (m Machine) state(name string) string {
	data, err := fs.ReadFile(m.State, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func tail(out string) string {
	const most = 2 << 10
	out = strings.TrimSpace(out)
	if len(out) > most {
		out = out[len(out)-most:]
	}
	return out
}
