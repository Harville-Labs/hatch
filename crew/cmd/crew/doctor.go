package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/crew/harness"
	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/crew/tools"
)

const probeTimeout = 15 * time.Second

// runDoctor reports each harness's CLI and sign-in, and the hatch backend.
func runDoctor(ctx context.Context, env environment, out io.Writer) error {
	fmt.Fprintf(out, "crew %s\n\nAgents on this machine:\n", version)
	for _, h := range harness.All {
		fmt.Fprintf(out, "  %-9s %s\n", h.Name, probe(ctx, env, h))
	}
	fmt.Fprintf(out, "\nLocal tasks keep state in %s and run in %s.\n", env.StateDir, env.WorkDir)
	cfg, err := loadConfig(env.ConfigDir)
	if err != nil {
		return err
	}
	if cfg.HatchURL == "" {
		fmt.Fprintln(out, "Backend: local. `crew hatch url <url>` runs tasks in hatch workspaces instead.")
		return nil
	}
	fmt.Fprintf(out, "Backend: hatch at %s\n", cfg.HatchURL)
	b, err := hatchBackend(env, cfg)
	if err != nil {
		return err
	}
	if b.Token == "" {
		fmt.Fprintf(out, "  no API token: make one at %s/account and store it with `crew hatch login`\n", cfg.HatchURL)
		return nil
	}
	check, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if err := b.Check(check); err != nil {
		fmt.Fprintf(out, "  the token doesn't work: %v\n", err)
		return nil
	}
	fmt.Fprintln(out, "  token works")
	return nil
}

func probe(ctx context.Context, env environment, h harness.Harness) string {
	cli, err := task.Find(h, env.Home)
	if err != nil {
		return fmt.Sprintf("not installed: curl -fsSL %s | bash", h.Installer)
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	ver, _ := exec.CommandContext(ctx, cli, "--version").Output()
	line := task.Clean(strings.SplitN(string(ver), "\n", 2)[0], 80)
	status := exec.CommandContext(ctx, cli, h.Status.Args...)
	status.Stdin = nil
	var output bytes.Buffer
	status.Stdout = &output
	err = status.Run()
	code := 0
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		return fmt.Sprintf("%s (%s); couldn't tell whether it is signed in: %v", cli, line, err)
	}
	signedIn, err := h.SignedIn(code, output.Bytes())
	switch {
	case err != nil:
		return fmt.Sprintf("%s (%s); couldn't tell whether it is signed in: %v", cli, line, err)
	case signedIn:
		return fmt.Sprintf("%s (%s), signed in", cli, line)
	}
	return fmt.Sprintf("%s (%s), not signed in: crew login %s", cli, line, h.Name)
}

// runServe serves the task tools over streamable HTTP at /mcp, for callers
// with the bearer token in --token-file, which it makes when missing.
func runServe(ctx context.Context, env environment, args []string) error {
	fs := flag.NewFlagSet("crew serve", flag.ContinueOnError)
	var b backendFlags
	b.register(fs, env)
	listen := fs.String("listen", "127.0.0.1:8765", "address to listen on; put TLS in front of anything but loopback")
	tokenPath := fs.String("token-file", filepath.Join(env.ConfigDir, serveToken), "file holding the bearer token callers send; made when missing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	backend, workspaces, err := b.open(env)
	if err != nil {
		return err
	}
	token, err := serverToken(*tokenPath)
	if err != nil {
		return err
	}
	server := tools.NewServer(backend, version, workspaces)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{SessionTimeout: 30 * time.Minute})
	mux := http.NewServeMux()
	mux.Handle("/mcp", requireToken(token, handler))
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	log.Info("serving the task tools", "url", "http://"+l.Addr().String()+"/mcp", "token_file", *tokenPath)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func serverToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		token := "crew_" + rand.Text() + rand.Text()
		if err := writePrivate(filepath.Dir(path), filepath.Base(path), []byte(token+"\n")); err != nil {
			return "", err
		}
		return token, nil
	}
	if err != nil {
		return "", err
	}
	token := string(trimToken(data))
	if len(token) < 32 {
		return "", fmt.Errorf("the token in %s is shorter than 32 characters; delete the file and crew serve makes a new one", path)
	}
	return token, nil
}

func requireToken(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="crew"`)
			http.Error(w, "send Authorization: Bearer <the token in crew serve's --token-file>", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		next.ServeHTTP(w, r)
	})
}
