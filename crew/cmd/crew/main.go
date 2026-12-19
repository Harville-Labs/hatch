// Command crew hands coding work to Claude Code, Codex and OpenCode on your
// own subscriptions, over MCP: on this machine, or in hatch workspaces.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/crew/harness"
	"github.com/Harville-Labs/hatch/crew/hatch"
	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/crew/tools"
)

var version = "dev"

const usage = `usage: crew <command> [flags]

Hand coding work to Claude Code, Codex and OpenCode on your own subscriptions, over MCP.

Commands:
  mcp                serve the task tools over stdio, for an MCP client on this machine
  serve              serve the task tools over streamable HTTP with a bearer token
  doctor [--json]    report which agent CLIs are installed and signed in, and the hatch backend
  mcp-config         print the MCP client config that runs this crew over stdio
  login <harness>    sign an agent CLI in with its own sign-in: claude, codex or opencode
  hatch url <url>    run tasks in the hatch at <url>, such as https://hatch.example.com
  hatch login        store a hatch API token, read from stdin or asked for
  hatch logout       forget the hatch API token
  version            print crew's version

mcp and serve take --backend local (run the CLIs here) or hatch (run them in hatch workspaces);
the default is hatch once 'crew hatch url' has set one, and local otherwise.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	env := readEnv()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "mcp":
		err = runMCP(ctx, env, args)
	case "serve":
		err = runServe(ctx, env, args)
	case "doctor":
		err = runDoctor(ctx, env, args, os.Stdout)
	case "mcp-config":
		err = runMCPConfig(os.Stdout)
	case "login":
		err = runLogin(env, args)
	case "hatch":
		err = runHatch(env, args, os.Stdin, os.Stdout)
	case "run-task":
		err = runTask(ctx, env, args)
	case "version", "--version":
		fmt.Println("crew " + version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "crew: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "crew:", err)
		os.Exit(1)
	}
}

// environment is everything crew reads from the environment, read once here.
type environment struct {
	Home      string
	StateDir  string
	WorkDir   string
	ConfigDir string
	Token     string
}

func readEnv() environment {
	home, _ := os.UserHomeDir()
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	e := environment{
		Home:      home,
		StateDir:  filepath.Join(state, "crew", "tasks"),
		WorkDir:   filepath.Join(home, "work"),
		ConfigDir: filepath.Join(config, "crew"),
		Token:     os.Getenv("CREW_HATCH_TOKEN"),
	}
	if v := os.Getenv("CREW_STATE_DIR"); v != "" {
		e.StateDir = v
	}
	if v := os.Getenv("CREW_WORK_DIR"); v != "" {
		e.WorkDir = v
	}
	return e
}

// backendFlags are the flags mcp and serve share.
type backendFlags struct {
	backend  string
	stateDir string
	workDir  string
}

func (b *backendFlags) register(fs *flag.FlagSet, env environment) {
	fs.StringVar(&b.backend, "backend", "", "where tasks run: local or hatch (default hatch once 'crew hatch url' set one, else local)")
	fs.StringVar(&b.stateDir, "state-dir", env.StateDir, "where local tasks keep their state (CREW_STATE_DIR)")
	fs.StringVar(&b.workDir, "work-dir", env.WorkDir, "where local tasks run and clone repos (CREW_WORK_DIR)")
}

// open picks the backend and says whether its tasks take a workspace.
func (b *backendFlags) open(env environment) (tools.Backend, bool, error) {
	cfg, err := loadConfig(env.ConfigDir)
	if err != nil {
		return nil, false, err
	}
	kind := b.backend
	if kind == "" {
		kind = "local"
		if cfg.HatchURL != "" {
			kind = "hatch"
		}
	}
	switch kind {
	case "local":
		return localStore(env, b.stateDir, b.workDir), false, nil
	case "hatch":
		hb, err := hatchBackend(env, cfg)
		return hb, true, err
	}
	return nil, false, fmt.Errorf("--backend must be local or hatch, not %q", kind)
}

func localStore(env environment, stateDir, workDir string) *task.Store {
	self, err := os.Executable()
	if err != nil {
		self = "crew"
	}
	return &task.Store{
		Dir:  stateDir,
		Work: workDir,
		Launch: func(id task.ID) *exec.Cmd {
			return exec.Command(self, "run-task", "--state-dir", stateDir, string(id))
		},
	}
}

func hatchBackend(env environment, cfg config) (*hatch.Backend, error) {
	if cfg.HatchURL == "" {
		return nil, errors.New("no hatch is set; run `crew hatch url https://<your hatch>` first")
	}
	token := env.Token
	if token == "" {
		data, err := os.ReadFile(filepath.Join(env.ConfigDir, tokenFile))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		token = string(trimToken(data))
	}
	return &hatch.Backend{Endpoint: cfg.HatchURL + "/mcp", Token: token, Version: version}, nil
}

func runMCP(ctx context.Context, env environment, args []string) error {
	fs := flag.NewFlagSet("crew mcp", flag.ContinueOnError)
	var b backendFlags
	b.register(fs, env)
	if err := fs.Parse(args); err != nil {
		return err
	}
	backend, workspaces, err := b.open(env)
	if err != nil {
		return err
	}
	return tools.NewServer(backend, version, workspaces).Run(ctx, &mcp.StdioTransport{})
}

func runLogin(env environment, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: crew login <%s>", joinNames())
	}
	h, err := harness.Named(args[0])
	if err != nil {
		return err
	}
	cli, err := task.Find(h, env.Home)
	if err != nil {
		return err
	}
	cmd := exec.Command(cli, h.Login...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// runTask runs one turn of a task, as the store launched it: file
// descriptor 3 is the task's alive lock, held until this process ends.
func runTask(ctx context.Context, env environment, args []string) error {
	fs := flag.NewFlagSet("crew run-task", flag.ContinueOnError)
	stateDir := fs.String("state-dir", env.StateDir, "the task's state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	id, err := task.ParseID(fs.Arg(0))
	if err != nil {
		return err
	}
	lock := os.NewFile(3, "alive.lock")
	if lock == nil {
		return errors.New("run-task runs only as crew starts it, holding the task's lock")
	}
	if _, err := lock.Stat(); err != nil {
		return errors.New("run-task runs only as crew starts it, holding the task's lock")
	}
	syscall.CloseOnExec(3)
	defer lock.Close()
	return task.Runner{Dir: *stateDir, Home: env.Home}.Run(ctx, id)
}

func joinNames() string {
	s := ""
	for i, n := range harness.Names() {
		if i > 0 {
			s += "|"
		}
		s += n
	}
	return s
}

func trimToken(data []byte) []byte {
	for len(data) > 0 && (data[len(data)-1] == '\n' || data[len(data)-1] == '\r' || data[len(data)-1] == ' ') {
		data = data[:len(data)-1]
	}
	return data
}
