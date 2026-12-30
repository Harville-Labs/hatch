package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/crew/taskhttp"
	"github.com/Harville-Labs/hatch/internal/activity"
	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/spawn"
	"github.com/Harville-Labs/hatch/internal/tunnel"
)

const prepareWait = time.Hour

func main() {
	listen := flag.String("listen", fmt.Sprintf(":%d", idle.Port), "address to serve the activity report on")
	interval := flag.Duration("interval", 10*time.Second, "how often to sample processes; a process counts once two samples see it")
	signIn := flag.String("sign-in", fmt.Sprintf(":%d", login.Port), "address to serve Remote Control sign-ins on, when "+login.SignInTokenEnv+" is set")
	envDir := flag.String("env-dir", "/etc/hatch/env", "directory of the User's credentials")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: hatch-activity [flags] -- command [args...]")
		fmt.Fprintln(flag.CommandLine.Output(), "Runs command (the workspace's sshd) and reports how long the workspace has gone unused, and what uses it.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 || *interval <= 0 {
		flag.Usage()
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	signInToken := os.Getenv(login.SignInTokenEnv)
	_ = os.Unsetenv(login.SignInTokenEnv)
	cmd := exec.Command(flag.Arg(0), flag.Args()[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		log.Error("start command", "command", flag.Arg(0), "err", err)
		os.Exit(1)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		for s := range signals {
			_ = cmd.Process.Signal(s)
		}
	}()

	home := os.Getenv("HOME")
	state := os.DirFS(filepath.Join(home, ".local/state/hatch"))
	harnesses := strings.Fields(os.Getenv("HATCH_REMOTE_CONTROL"))
	base := idle.Baseline{Init: 1, Reporter: os.Getpid(), Listener: cmd.Process.Pid}
	tracker := activity.New(os.DirFS("/proc"), state, base, harnesses, *interval, time.Now)
	if len(harnesses) > 0 {
		tracker.RemoteControl = activity.RemoteControlStates(state, harnesses)
	}
	if os.Getenv("HATCH_REPO") != "" || os.Getenv("HATCH_SETUP") != "" {
		tracker.Setup = activity.SetupState(state)
	}
	if signInToken != "" {
		go serveSignIns(*signIn, signInToken, home, *envDir, harnesses, tracker, log)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go tracker.Run(ctx, *interval, log)
	server := &http.Server{Addr: *listen, Handler: tracker, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Error("serve activity report; the workspace won't sleep when idle", "err", err)
		}
	}()

	_ = cmd.Wait()
	cancel()
	code := cmd.ProcessState.ExitCode()
	if code < 0 {
		code = 1
	}
	os.Exit(code)
}

func serveSignIns(addr, token, home, envDir string, names []string, tracker *activity.Tracker, log *slog.Logger) {
	w := &login.Workspace{
		Home:    home,
		HomeFS:  os.DirFS(home),
		Env:     os.DirFS(envDir),
		States:  tracker.RemoteControl,
		Busy:    tracker.Busy,
		Run:     login.ShellRun(home, 10*time.Second),
		Command: func(ctx context.Context, args []string) *exec.Cmd { return login.Shell(ctx, home, args) },
		Wait:    30 * time.Second,
		Grace:   3 * time.Second,
	}
	for _, name := range names {
		if h, ok := login.HarnessNamed(name); ok {
			w.Harnesses = append(w.Harnesses, h)
		}
	}
	tasks := taskStore(home)
	start, err := spawn.Machine{
		Dir:    "/etc/hatch/mcp",
		Home:   home,
		State:  os.DirFS(filepath.Join(home, ".local", "state", "hatch")),
		Clones: os.Getenv("HATCH_REPO") != "",
		Tasks:  tasks,
		Shell:  func(ctx context.Context, args []string) *exec.Cmd { return login.Shell(ctx, home, args) },
	}.Hold()
	if err != nil {
		log.Error("queue the task this workspace was spawned for", "err", err)
	}
	if err := tasks.Reconcile(); err != nil {
		log.Warn("couldn't fail the tasks a restart cut off", "err", err)
	}
	if start != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), prepareWait)
			defer cancel()
			if err := start(ctx); err != nil {
				log.Error("start the agent this workspace was spawned for", "err", err)
			}
		}()
	}
	mux := http.NewServeMux()
	mux.Handle("/tasks", login.Bearer(token, taskhttp.Handler(tasks)))
	mux.Handle("/tasks/", login.Bearer(token, taskhttp.Handler(tasks)))
	commands := login.Bearer(token, command.Handler(&command.Runner{
		Home:  home,
		Dir:   filepath.Join(home, ".local", "state", "hatch", "commands"),
		Shell: func(args []string) *exec.Cmd { return login.Shell(context.Background(), home, args) },
		Log:   log,
	}))
	mux.Handle("/commands", commands)
	mux.Handle("/commands/", commands)
	mux.Handle("/files/", commands)
	mux.Handle("/tunnel/", login.Bearer(token, tunnel.Handler()))
	mux.Handle("/", w.Handler(token))
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		log.Error("serve Remote Control sign-ins, agent tasks and commands; sign in over SSH instead", "err", err)
	}
}

func taskStore(home string) *task.Store {
	dir := filepath.Join(home, ".local", "state", "hatch", "tasks")
	return &task.Store{
		Dir:  dir,
		Work: filepath.Join(home, "work"),
		Launch: func(id task.ID) *exec.Cmd {
			return login.Shell(context.Background(), home, []string{"crew", "run-task", "--state-dir", dir, string(id)})
		},
	}
}
