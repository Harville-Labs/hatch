package main

import (
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/urfave/cli/v2"
	"golang.org/x/sync/errgroup"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/flags"
	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/idler"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/telemetry"
)

const (
	probeTimeout = 3 * time.Second
	// stallGrace is how long past three intervals a round may take before
	// the liveness probe reports the idler stalled.
	stallGrace = time.Minute
)

func main() {
	app := &cli.App{
		Name:  "hatch-idler",
		Usage: "suspend workspaces that have been idle longer than their idle timeout, and restart unused ones onto new images",
		Flags: append([]cli.Flag{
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
				Value:   idle.Never,
			},
			&cli.StringFlag{
				Name:    "update-after",
				Usage:   "how long a workspace whose pod runs older images than it is set to must go unused before it restarts onto them; 0 or never turns it off",
				EnvVars: []string{"HATCH_UPDATE_AFTER"},
				Value:   "15m",
			},
			&cli.DurationFlag{
				Name:    "interval",
				Usage:   "how often to check every workspace",
				EnvVars: []string{"HATCH_IDLE_INTERVAL"},
				Value:   time.Minute,
			},
		}, flags.Telemetry()...),
		Action: run,
	}
	if err := app.Run(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "hatch-idler:", err)
		os.Exit(1)
	}
}

func run(c *cli.Context) error {
	log, err := flags.Logger(c)
	if err != nil {
		return err
	}
	timeout, err := idle.ParseTimeout(c.String("idle-timeout"), 0)
	if err != nil {
		return fmt.Errorf("HATCH_IDLE_TIMEOUT: %w", err)
	}
	updateAfter, err := idle.ParseTimeout(c.String("update-after"), 0)
	if err != nil {
		return fmt.Errorf("HATCH_UPDATE_AFTER: %w", err)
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
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	registry := telemetry.NewRegistry()
	i := &idler.Idler{
		Fleet:       sandbox.NewIdleFleet(clientset, pods, c.String("namespace")),
		Probe:       idler.HTTPProbe(probeTimeout),
		Timeout:     timeout,
		UpdateAfter: updateAfter,
		Log:         log,
		Metrics:     idler.NewMetrics(registry),
	}
	metricsListener, err := net.Listen("tcp", c.String("metrics-listen"))
	if err != nil {
		return fmt.Errorf("listen on %s for metrics: %w", c.String("metrics-listen"), err)
	}
	stall := 3*c.Duration("interval") + stallGrace
	server := &telemetry.Server{Gatherer: registry, Live: i.Stalled(time.Now(), stall), Ready: telemetry.Always, Log: log}
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { return server.Serve(ctx, metricsListener) })
	group.Go(func() error {
		log.Info("watching workspaces", "namespace", c.String("namespace"), "idleTimeout", timeout, "updateAfter", updateAfter, "interval", c.Duration("interval"))
		i.Run(ctx, c.Duration("interval"))
		return nil
	})
	return group.Wait()
}
