package main

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/urfave/cli/v2"
	"golang.org/x/crypto/ssh"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"
	extensionsclient "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
)

var version = "dev"

func main() {
	app := &cli.App{
		Name:  "hatch-api",
		Usage: "serve the hatch MCP server over SSH to the hatch gateway",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "namespace", Usage: "namespace holding the workspace Sandboxes and Users", EnvVars: []string{"HATCH_NAMESPACE"}, Required: true},
			&cli.StringFlag{Name: "listen", Usage: "address the SSH server listens on", EnvVars: []string{"HATCH_API_LISTEN"}, Value: ":2222"},
			&cli.PathFlag{Name: "host-key", Usage: "the API's SSH host private key", EnvVars: []string{"HATCH_API_HOST_KEY"}, Value: "/etc/hatch/api/ssh_host_ed25519_key"},
			&cli.PathFlag{Name: "gateway-key", Usage: "the gateway's upstream public key, the only key allowed to connect", EnvVars: []string{"HATCH_API_GATEWAY_KEY"}, Value: "/etc/hatch/api/authorized_keys"},
			&cli.PathFlag{Name: "config", Usage: "settings file rendered by the chart", EnvVars: []string{"HATCH_API_CONFIG"}, Value: "/etc/hatch/config/config.yaml"},
			&cli.PathFlag{Name: "template", Usage: "workspace Sandbox template rendered by the chart", EnvVars: []string{"HATCH_API_TEMPLATE"}, Value: "/etc/hatch/config/workspace.yaml"},
			&cli.PathFlag{Name: "build-template", Usage: "image build Job template rendered by the chart", EnvVars: []string{"HATCH_API_BUILD_TEMPLATE"}, Value: "/etc/hatch/config/build.yaml"},
			&cli.DurationFlag{Name: "restart-timeout", Usage: "how long update_workspace waits for a pod to stop before restarting it", EnvVars: []string{"HATCH_API_RESTART_TIMEOUT"}, Value: api.DefaultRestartTimeout},
		},
		Action: run,
	}
	if err := app.Run(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "hatch-api:", err)
		os.Exit(1)
	}
}

func run(c *cli.Context) error {
	cfg, err := loadConfig(c.Path("config"), c.Path("template"), c.Path("build-template"))
	if err != nil {
		return err
	}
	hostKeyPEM, err := os.ReadFile(c.Path("host-key"))
	if err != nil {
		return fmt.Errorf("read host key: %w", err)
	}
	hostKey, err := ssh.ParsePrivateKey(hostKeyPEM)
	if err != nil {
		return fmt.Errorf("host key %s must be an unencrypted OpenSSH or PEM private key: %w", c.Path("host-key"), err)
	}
	gatewayText, err := os.ReadFile(c.Path("gateway-key"))
	if err != nil {
		return fmt.Errorf("read gateway key: %w", err)
	}
	gatewayKey, _, _, _, err := ssh.ParseAuthorizedKey(gatewayText)
	if err != nil {
		return fmt.Errorf("gateway key %s must be one public key in authorized_keys format: %w", c.Path("gateway-key"), err)
	}
	restConfig, err := kubeconfig.Load()
	if err != nil {
		return err
	}
	clientset, err := versioned.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create Sandbox client: %w", err)
	}
	extensions, err := extensionsclient.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create SandboxClaim client: %w", err)
	}
	users, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create User client: %w", err)
	}
	kube, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create Job client: %w", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	server := &api.SSHServer{
		HostKey: hostKey,
		Gateway: gatewayKey,
		Service: &api.Service{
			Config:         cfg,
			Fleet:          sandbox.NewFleet(clientset, extensions, users, c.String("namespace")),
			Builds:         sandbox.NewBuilds(kube, c.String("namespace")),
			Now:            time.Now,
			RestartTimeout: c.Duration("restart-timeout"),
		},
		Version: version,
		Log:     log,
	}
	l, err := net.Listen("tcp", c.String("listen"))
	if err != nil {
		return fmt.Errorf("listen on %s: %w", c.String("listen"), err)
	}
	ctx, stop := signal.NotifyContext(c.Context, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	log.Info("serving MCP over SSH", "addr", l.Addr().String())
	return server.Serve(ctx, l)
}

func loadConfig(settingsPath, templatePath, buildPath string) (control.Config, error) {
	settings, err := os.ReadFile(settingsPath)
	if err != nil {
		return control.Config{}, fmt.Errorf("read settings: %w", err)
	}
	template, err := os.ReadFile(templatePath)
	if err != nil {
		return control.Config{}, fmt.Errorf("read workspace template: %w", err)
	}
	build, err := os.ReadFile(buildPath)
	if err != nil {
		return control.Config{}, fmt.Errorf("read build template: %w", err)
	}
	cfg, err := control.ParseConfig(settings, template, build)
	if err != nil {
		return control.Config{}, fmt.Errorf("%s, %s, %s: %w", settingsPath, templatePath, buildPath, err)
	}
	return cfg, nil
}
