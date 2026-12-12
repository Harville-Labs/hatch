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

	"github.com/Harville-Labs/hatch/internal/activity"
	"github.com/Harville-Labs/hatch/internal/idle"
)

func main() {
	listen := flag.String("listen", fmt.Sprintf(":%d", idle.Port), "address to serve the activity report on")
	interval := flag.Duration("interval", 10*time.Second, "how often to sample processes; a process counts once two samples see it")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: hatch-activity [flags] -- command [args...]")
		fmt.Fprintln(flag.CommandLine.Output(), "Runs command (the workspace's sshd) and reports how long nothing else has run beside it.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 || *interval <= 0 {
		flag.Usage()
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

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

	tracker := activity.New(os.DirFS("/proc"), []int{1, os.Getpid(), cmd.Process.Pid}, time.Now)
	if harnesses := strings.Fields(os.Getenv("HATCH_REMOTE_CONTROL")); len(harnesses) > 0 {
		tracker.RemoteControl = activity.RemoteControlStates(os.DirFS(filepath.Join(os.Getenv("HOME"), ".local/state/hatch")), harnesses)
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
