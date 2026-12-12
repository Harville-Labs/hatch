package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/urfave/cli/v2"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/idler"
	"github.com/Harville-Labs/hatch/internal/sandbox"
)

const probeTimeout = 3 * time.Second

func main() {
	app := &cli.App{
		Name:  "hatch-idler",
		Usage: "suspend workspaces that have been idle longer than their idle timeout",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:     "namespace",
				Usage:    "namespace holding the workspace Sandboxes",
				EnvVars:  []string{"HATCH_NAMESPACE"},
				Required: true,
			},
			&cli.StringFlag{
				Name:    "idle-timeout",
				Usage:   "idle timeout for workspaces without the " + idle.TimeoutAnnotation + " annotation; 0 or never disables it",
				EnvVars: []string{"HATCH_IDLE_TIMEOUT"},
				Value:   "30m",
			},
			&cli.DurationFlag{
				Name:    "interval",
				Usage:   "how often to check every workspace",
				EnvVars: []string{"HATCH_IDLE_INTERVAL"},
				Value:   time.Minute,
			},
		},
		Action: run,
	}
	if err := app.Run(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "hatch-idler:", err)
		os.Exit(1)
	}
}

func run(c *cli.Context) error {
	timeout, err := idle.ParseTimeout(c.String("idle-timeout"), 0)
	if err != nil {
		return fmt.Errorf("HATCH_IDLE_TIMEOUT: %w", err)
	}
	if c.Duration("interval") <= 0 {
		return fmt.Errorf("HATCH_IDLE_INTERVAL must be positive, got %s", c.Duration("interval"))
	}
	restConfig, err := kubeconfig.Load()
	if err != nil {
		return err
	}
	clientset, err := versioned.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create Sandbox client: %w", err)
	}
	pods, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return fmt.Errorf("create Pod client: %w", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	i := &idler.Idler{
		Fleet:   sandbox.NewIdleFleet(clientset, pods, c.String("namespace")),
		Probe:   idler.HTTPProbe(probeTimeout),
		Timeout: timeout,
		Log:     log,
	}
	log.Info("watching workspaces", "namespace", c.String("namespace"), "idleTimeout", timeout, "interval", c.Duration("interval"))
	i.Run(ctx, c.Duration("interval"))
	return nil
}
