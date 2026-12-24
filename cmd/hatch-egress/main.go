package main

import (
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"github.com/urfave/cli/v2"
	"golang.org/x/sync/errgroup"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/flags"
	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/egress"
	"github.com/Harville-Labs/hatch/internal/egress/proxy"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/telemetry"
)

var version = "dev"

const (
	kubeQPS   = 50
	kubeBurst = 100
)

func main() {
	app := &cli.App{
		Name:    "hatch-egress",
		Version: version,
		Usage:   "proxy workspaces' outbound HTTP and HTTPS to the domains each may reach, and add the credentials they may use but not read",
		Flags: append([]cli.Flag{
			&cli.StringFlag{Name: "namespace", Usage: "namespace holding the workspace Sandboxes", EnvVars: []string{"HATCH_NAMESPACE"}, Required: true},
			&cli.StringFlag{Name: "listen", Usage: "address the proxy listens on", EnvVars: []string{"HATCH_EGRESS_LISTEN"}, Value: ":3128"},
			&cli.PathFlag{Name: "config", Usage: "settings file rendered by the chart", EnvVars: []string{"HATCH_EGRESS_CONFIG"}, Value: "/etc/hatch/egress/config.yaml"},
			&cli.PathFlag{Name: "ca", Usage: "directory holding tls.crt and tls.key of the CA that signs for the hosts with a secret", EnvVars: []string{"HATCH_EGRESS_CA"}, Value: "/etc/hatch/egress-ca"},
			&cli.PathFlag{Name: "secrets", Usage: "directory holding the entries of Secret hatch-egress-secrets", EnvVars: []string{"HATCH_EGRESS_SECRETS"}, Value: "/etc/hatch/egress-secrets"},
			&cli.Int64Flag{Name: "memory-limit", Usage: "bytes of memory the container may use; the Go runtime keeps to three quarters of it; 0 means no limit", EnvVars: []string{"HATCH_EGRESS_MEMORY_LIMIT"}},
		}, flags.Telemetry()...),
		Action: run,
	}
	if err := app.Run(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "hatch-egress:", err)
		os.Exit(1)
	}
}

func run(c *cli.Context) error {
	log, err := flags.Logger(c)
	if err != nil {
		return err
	}
	if limit := c.Int64("memory-limit"); limit > 0 {
		debug.SetMemoryLimit(limit / 4 * 3)
	}
	settings, err := os.ReadFile(c.Path("config"))
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	rules, err := egress.ParseRules(settings)
	if err != nil {
		return fmt.Errorf("%s: %w", c.Path("config"), err)
	}
	ca, err := loadCA(c.Path("ca"))
	if err != nil {
		return err
	}
	restConfig, err := kubeconfig.Load()
	if err != nil {
		return err
	}
	restConfig.QPS, restConfig.Burst = kubeQPS, kubeBurst
	clientset, err := versioned.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create Sandbox client: %w", err)
	}
	pods, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create Pod client: %w", err)
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	registry := telemetry.NewRegistry()
	secrets := &proxy.SecretDir{Dir: c.Path("secrets"), Log: log}
	server := &proxy.Server{
		Rules:    rules,
		Identify: sandbox.NewEgressSources(clientset, pods, c.String("namespace")).Identify,
		Secrets:  secrets.Secrets,
		CA:       ca,
		Log:      log,
		Metrics:  proxy.NewMetrics(registry),
	}
	listener, err := net.Listen("tcp", c.String("listen"))
	if err != nil {
		return fmt.Errorf("listen on %s: %w", c.String("listen"), err)
	}
	metricsListener, err := net.Listen("tcp", c.String("metrics-listen"))
	if err != nil {
		return fmt.Errorf("listen on %s for metrics: %w", c.String("metrics-listen"), err)
	}
	metrics := &telemetry.Server{Gatherer: registry, Live: telemetry.Always, Ready: telemetry.Always, Log: log}
	log.Info("proxying workspaces' egress", "addr", listener.Addr().String(), "namespace", c.String("namespace"), "secrets", len(secrets.Secrets()))
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { return server.Serve(ctx, listener) })
	group.Go(func() error { return metrics.Serve(ctx, metricsListener) })
	return group.Wait()
}

func loadCA(dir string) (*proxy.CA, error) {
	cert, err := os.ReadFile(filepath.Join(dir, "tls.crt"))
	if err != nil {
		return nil, fmt.Errorf("read the egress CA: %w", err)
	}
	key, err := os.ReadFile(filepath.Join(dir, "tls.key"))
	if err != nil {
		return nil, fmt.Errorf("read the egress CA: %w", err)
	}
	return proxy.ParseCA(cert, key)
}
