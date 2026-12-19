package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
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

// doctorReport is what doctor finds, printed as text or, with --json, as is.
type doctorReport struct {
	Version  string        `json:"version"`
	Ready    bool          `json:"ready"`
	Agents   []agentReport `json:"agents"`
	StateDir string        `json:"stateDir"`
	WorkDir  string        `json:"workDir"`
	Backend  backendReport `json:"backend"`
}

type agentReport struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
	SignedIn  bool   `json:"signedIn"`
	Problem   string `json:"problem,omitempty"`
	Fix       string `json:"fix,omitempty"`
}

type backendReport struct {
	Kind     string `json:"kind"`
	HatchURL string `json:"hatchUrl,omitempty"`
	Token    string `json:"token,omitempty"`
	Problem  string `json:"problem,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

const (
	tokenMissing = "missing"
	tokenFailed  = "failed"
	tokenWorks   = "works"
)

// runDoctor reports each harness's CLI and sign-in, and the hatch backend.
func runDoctor(ctx context.Context, env environment, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("crew doctor", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the report as JSON, for a script or agent")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report, err := diagnose(ctx, env)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	printReport(out, report)
	return nil
}

func diagnose(ctx context.Context, env environment) (doctorReport, error) {
	r := doctorReport{Version: version, StateDir: env.StateDir, WorkDir: env.WorkDir, Agents: []agentReport{}}
	for _, h := range harness.All {
		a := probe(ctx, env, h)
		r.Agents = append(r.Agents, a)
		r.Ready = r.Ready || a.SignedIn
	}
	cfg, err := loadConfig(env.ConfigDir)
	if err != nil {
		return r, err
	}
	if cfg.HatchURL == "" {
		r.Backend = backendReport{Kind: "local", Fix: "`crew hatch url <url>` runs tasks in hatch workspaces instead"}
		return r, nil
	}
	r.Ready = false
	r.Backend = backendReport{Kind: "hatch", HatchURL: cfg.HatchURL}
	b, err := hatchBackend(env, cfg)
	if err != nil {
		return r, err
	}
	if b.Token == "" {
		r.Backend.Token = tokenMissing
		r.Backend.Fix = fmt.Sprintf("the owner makes an API token at %s/account#tokens; store it with `crew hatch login` on stdin, or set CREW_HATCH_TOKEN", cfg.HatchURL)
		return r, nil
	}
	check, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if err := b.Check(check); err != nil {
		r.Backend.Token, r.Backend.Problem = tokenFailed, err.Error()
		r.Backend.Fix = fmt.Sprintf("check the URL, or have the owner make a new API token at %s/account#tokens and store it with `crew hatch login`", cfg.HatchURL)
		return r, nil
	}
	r.Backend.Token, r.Ready = tokenWorks, true
	return r, nil
}

func printReport(out io.Writer, r doctorReport) {
	fmt.Fprintf(out, "crew %s\n\nAgents on this machine:\n", r.Version)
	for _, a := range r.Agents {
		fmt.Fprintf(out, "  %-9s %s\n", a.Name, describeAgent(a))
	}
	fmt.Fprintf(out, "\nLocal tasks keep state in %s and run in %s.\n", r.StateDir, r.WorkDir)
	b := r.Backend
	if b.Kind == "local" {
		fmt.Fprintf(out, "Backend: local. %s.\n", b.Fix)
		return
	}
	fmt.Fprintf(out, "Backend: hatch at %s\n", b.HatchURL)
	switch b.Token {
	case tokenMissing:
		fmt.Fprintf(out, "  no API token: %s\n", b.Fix)
	case tokenFailed:
		fmt.Fprintf(out, "  the token doesn't work: %s; %s\n", b.Problem, b.Fix)
	default:
		fmt.Fprintln(out, "  token works")
	}
}

func describeAgent(a agentReport) string {
	switch {
	case !a.Installed:
		return "not installed: " + a.Fix
	case a.Problem != "":
		return fmt.Sprintf("%s (%s); %s", a.Path, a.Version, a.Problem)
	case a.SignedIn:
		return fmt.Sprintf("%s (%s), signed in", a.Path, a.Version)
	}
	return fmt.Sprintf("%s (%s), not signed in: %s", a.Path, a.Version, a.Fix)
}

func probe(ctx context.Context, env environment, h harness.Harness) agentReport {
	a := agentReport{Name: h.Name}
	cli, err := task.Find(h, env.Home)
	if err != nil {
		a.Fix = fmt.Sprintf("curl -fsSL %s | bash", h.Installer)
		return a
	}
	a.Installed, a.Path = true, cli
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	ver, _ := exec.CommandContext(ctx, cli, "--version").Output()
	a.Version = task.Clean(strings.SplitN(string(ver), "\n", 2)[0], 80)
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
		a.Problem = fmt.Sprintf("couldn't tell whether it is signed in: %v", err)
		return a
	}
	signedIn, err := h.SignedIn(code, output.Bytes())
	switch {
	case err != nil:
		a.Problem = fmt.Sprintf("couldn't tell whether it is signed in: %v", err)
	case signedIn:
		a.SignedIn = true
	default:
		a.Fix = "crew login " + h.Name
	}
	return a
}

// runMCPConfig prints the MCP client config that runs this crew over stdio.
func runMCPConfig(out io.Writer) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find crew's own path for the config: %w", err)
	}
	type server struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]map[string]server{"mcpServers": {"crew": {Command: self, Args: []string{"mcp"}}}})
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
