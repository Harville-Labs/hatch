package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

const (
	codeWait = 30 * time.Second
	grace    = 3 * time.Second
	linger   = 2 * time.Minute

	isolationWait = 10 * time.Second
	maxScreen     = 1 << 20
)

func main() {
	listen := flag.String("listen", fmt.Sprintf(":%d", login.Port), "address to serve the login's status on")
	install := flag.String("install", "", "shell command that installs the CLI when the login command isn't on PATH")
	logout := flag.String("logout", "", "empty this login file in place and exit, instead of logging in")
	check := flag.String("check", "", "exit 0 if this harness is signed in, 1 if it isn't, and 3 if that can't be told")
	loginFile := flag.String("login-file", "", "print the path of this harness's login file, or nothing when it has none, and exit")
	reason := flag.Bool("reason", false, "read a harness's last screen on stdin, print one line that says why it stopped, without secrets, and exit; the arguments are its exit status and signal")
	envDir := flag.String("env-dir", "/etc/hatch/env", "directory of the User's credentials, for --check")
	forge := flag.String("forge", "", "the forge the command links: show its device code and the account it links")
	models := flag.String("models", "", "ask the OpenAI-compatible server at this base URL for its models, with the key in "+login.ProbeKeyEnv+", and write the result to --result")
	result := flag.String("result", "/dev/termination-log", "file a --models probe writes its result to")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: hatch-login [flags] -- command [args...]")
		fmt.Fprintln(flag.CommandLine.Output(), "       hatch-login --logout <file>")
		fmt.Fprintln(flag.CommandLine.Output(), "       hatch-login --check <harness>")
		fmt.Fprintln(flag.CommandLine.Output(), "       hatch-login --login-file <harness>")
		fmt.Fprintln(flag.CommandLine.Output(), "       hatch-login --reason -- <exit status> <signal>")
		fmt.Fprintln(flag.CommandLine.Output(), "       hatch-login --models <base URL>")
		fmt.Fprintln(flag.CommandLine.Output(), "Runs an agent CLI's login command and serves its authorize URL, takes the code, and reports the outcome.")
		fmt.Fprintln(flag.CommandLine.Output(), "HATCH_LOGIN_TOKEN is the bearer token a caller must send.")
		flag.PrintDefaults()
	}
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if *logout != "" {
		if err := login.Logout(*logout); err != nil {
			log.Error("log out", "err", err)
			os.Exit(1)
		}
		log.Info("logged out")
		return
	}
	if *check != "" {
		os.Exit(checkExit(*check, *envDir))
	}
	if *loginFile != "" {
		h, _ := login.HarnessNamed(*loginFile)
		fmt.Println(h.LoginFile(os.Getenv("HOME")))
		return
	}
	if *reason {
		screen, _ := io.ReadAll(io.LimitReader(os.Stdin, maxScreen))
		fmt.Println(login.Reason(string(screen), flag.Arg(0), flag.Arg(1)))
		return
	}
	if *models != "" {
		if host := os.Getenv("KUBERNETES_SERVICE_HOST"); host != "" {
			ctx, cancel := context.WithTimeout(context.Background(), isolationWait)
			api := login.DialTCP(net.JoinHostPort(host, os.Getenv("KUBERNETES_SERVICE_PORT")), time.Second)
			if !login.AwaitIsolation(ctx, api, 200*time.Millisecond) {
				log.Warn("the Kubernetes API still answers this pod, so no NetworkPolicy holds it; probing anyway")
			}
			cancel()
		}
		probe := login.ProbeModels(context.Background(), login.ProbeClient, *models, os.Getenv(login.ProbeKeyEnv))
		if err := os.WriteFile(*result, probe.Encode(), 0o644); err != nil {
			log.Error("write the model probe's result", "err", err)
			os.Exit(1)
		}
		log.Info("probed the model server", "state", probe.State, "models", len(probe.Models)+probe.More)
		return
	}
	token := os.Getenv("HATCH_LOGIN_TOKEN")
	if flag.NArg() == 0 || token == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	session := login.NewSession(codeWait, grace)
	if *forge != "" {
		f, ok := login.ForgeNamed(*forge)
		if !ok {
			fmt.Fprintf(os.Stderr, "hatch-login: unknown forge %q\n", *forge)
			os.Exit(2)
		}
		session.FindAccount(login.LinkedAccount)
		if f.DeviceCode {
			session.FindUserCode(login.DeviceCode)
		}
	}
	server := &http.Server{Addr: *listen, Handler: login.Handler(session, token), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Error("serve the login", "err", err)
			stop()
		}
	}()
	go func() {
		if _, err := exec.LookPath(flag.Arg(0)); err != nil && *install != "" {
			log.Info("installing the CLI", "command", flag.Arg(0))
			setup := exec.CommandContext(ctx, "sh", "-c", *install)
			setup.Stdout, setup.Stderr = os.Stderr, os.Stderr
			if err := setup.Run(); err != nil {
				session.Fail("couldn't install " + flag.Arg(0) + ": " + err.Error())
				return
			}
		}
		session.Run(exec.CommandContext(ctx, flag.Arg(0), flag.Args()[1:]...))
	}()

	select {
	case <-ctx.Done():
	case <-session.Done():
		log.Info("the login ended", "state", session.Status().State)
		select {
		case <-ctx.Done():
		case <-time.After(linger):
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
}

func checkExit(name, envDir string) int {
	h, ok := login.HarnessNamed(name)
	if !ok {
		fmt.Fprintf(os.Stderr, "hatch-login: unknown harness %q\n", name)
		return 2
	}
	home := os.Getenv("HOME")
	switch h.Check(context.Background(), os.DirFS(home), os.DirFS(envDir), login.ShellRun(home, 10*time.Second)) {
	case login.Yes:
		return 0
	case login.No:
		return 1
	}
	return 3
}
