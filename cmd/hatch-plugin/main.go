package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/tg123/sshpiper/libadmin"
	"github.com/tg123/sshpiper/libplugin"
	"github.com/urfave/cli/v2"
	"golang.org/x/crypto/ssh"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/flags"
	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/telemetry"
)

// logConfig is set from the flags before sshpiperd asks the plugin to
// configure its logger. The plugin ignores the level sshpiperd passes, so
// HATCH_LOG_LEVEL governs the plugin as it does the other binaries.
var logConfig telemetry.Log

func main() {
	libplugin.CreateAndRunPluginTemplate(&libplugin.PluginTemplate{
		Name:  "hatch",
		Usage: "route SSH logins to agent-sandbox workspaces, waking suspended ones",
		Flags: append([]cli.Flag{
			&cli.StringFlag{
				Name:     "namespace",
				Usage:    "namespace holding the workspace Sandboxes and the Users that own them",
				EnvVars:  []string{"HATCH_NAMESPACE"},
				Required: true,
			},
			&cli.DurationFlag{
				Name:    "wake-timeout",
				Usage:   "how long a login waits for a workspace to become ready; keep it below SSHPIPERD_LOGIN_GRACE_TIME",
				EnvVars: []string{"HATCH_WAKE_TIMEOUT"},
				Value:   gateway.DefaultWakeTimeout,
			},
			&cli.PathFlag{
				Name:    "upstream-key",
				Usage:   "private key the gateway signs in to workspaces with",
				EnvVars: []string{"HATCH_UPSTREAM_KEY"},
				Value:   "/etc/hatch/gateway/upstream_key",
			},
			&cli.StringFlag{
				Name:     "api-addr",
				Usage:    "host:port of the hatch API's SSH server, where logins as the reserved user hatch go",
				EnvVars:  []string{"HATCH_API_ADDR"},
				Required: true,
			},
			&cli.PathFlag{
				Name:    "api-host-key",
				Usage:   "the hatch API's public host key, in authorized_keys format",
				EnvVars: []string{"HATCH_API_HOST_KEY"},
				Value:   "/etc/hatch/gateway/api_host_key.pub",
			},
			&cli.StringFlag{
				Name:    "sshpiperd-addr",
				Usage:   "address sshpiperd accepts SSH on; /readyz fails while it refuses connections",
				EnvVars: []string{"HATCH_SSHPIPERD_ADDR"},
				Value:   "127.0.0.1:2222",
			},
			&cli.StringFlag{
				Name:    "sshpiperd-admin-addr",
				Usage:   "address of sshpiperd's admin API, which the plugin uses to end the sessions of revoked keys; the image serves it on loopback only",
				EnvVars: []string{"HATCH_SSHPIPERD_ADMIN_ADDR"},
				Value:   "127.0.0.1:2224",
			},
		}, flags.Telemetry()...),
		CreateConfig: createConfig,
		ConfigLogger: func(w io.Writer, _ string, _ bool) {
			slog.SetDefault(logConfig.Logger(w))
		},
	})
}

func createConfig(c *cli.Context) (*libplugin.SshPiperPluginConfig, error) {
	var err error
	if logConfig, err = flags.Log(c); err != nil {
		return nil, err
	}
	upstreamKey, err := os.ReadFile(c.Path("upstream-key"))
	if err != nil {
		return nil, fmt.Errorf("read upstream key: %w", err)
	}
	if _, err := ssh.ParsePrivateKey(upstreamKey); err != nil {
		return nil, fmt.Errorf("upstream key %s must be an unencrypted OpenSSH or PEM private key: %w", c.Path("upstream-key"), err)
	}
	apiHostKeyText, err := os.ReadFile(c.Path("api-host-key"))
	if err != nil {
		return nil, fmt.Errorf("read API host key: %w", err)
	}
	apiHostKey, _, _, _, err := ssh.ParseAuthorizedKey(apiHostKeyText)
	if err != nil {
		return nil, fmt.Errorf("API host key %s must be one public key in authorized_keys format: %w", c.Path("api-host-key"), err)
	}
	restConfig, err := kubeconfig.Load()
	if err != nil {
		return nil, err
	}
	clientset, err := versioned.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("create Sandbox client: %w", err)
	}
	users, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("create User client: %w", err)
	}
	admin, err := libadmin.NewClient(c.String("sshpiperd-admin-addr"), libadmin.DialOptions{Insecure: true})
	if err != nil {
		return nil, fmt.Errorf("sshpiperd admin API at %s: %w", c.String("sshpiperd-admin-addr"), err)
	}
	registry := telemetry.NewRegistry()
	g := &gateway.Gateway{
		Sandboxes:   sandbox.New(clientset, users, c.String("namespace")),
		WakeTimeout: c.Duration("wake-timeout"),
		UpstreamKey: upstreamKey,
		API:         gateway.API{Addr: c.String("api-addr"), HostKey: apiHostKey},
		Metrics:     gateway.NewMetrics(registry),
		Admin:       admin,
	}
	go g.WatchSessions(context.Background(), gateway.SessionCheckInterval)
	if err := serveTelemetry(c.String("metrics-listen"), c.String("sshpiperd-addr"), registry); err != nil {
		return nil, err
	}
	return g.PluginConfig(), nil
}

// serveTelemetry serves the plugin's metrics from its own listener. The plugin
// runs as a child of sshpiperd, which speaks gRPC to it over stdin and stdout
// and has no way to pass on a scrape, so the plugin listens itself, in the
// pod's network namespace.
func serveTelemetry(addr, sshpiperd string, registry *prometheus.Registry) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s for metrics: %w", addr, err)
	}
	server := &telemetry.Server{Gatherer: registry, Log: logConfig.Logger(os.Stderr), Live: telemetry.Always, Ready: func(ctx context.Context) error {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", sshpiperd)
		if err != nil {
			return fmt.Errorf("sshpiperd at %s: %w", sshpiperd, err)
		}
		return conn.Close()
	}}
	go func() {
		if err := server.Serve(context.Background(), l); err != nil {
			server.Log.Error("metrics server stopped", "err", err)
		}
	}()
	return nil
}
