package main

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/urfave/cli/v2"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sync/errgroup"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"
	extensionsclient "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/flags"
	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/ci"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/telemetry"
)

var version = "dev"

// followInterval is how often the API saves the default images into the
// workspaces that follow them. The default changes only when the API starts
// with a new chart, so later passes retry what conflicted.
const followInterval = 5 * time.Minute

func main() {
	app := &cli.App{
		Name:    "hatch-api",
		Version: version,
		Usage:   "serve the hatch MCP server over SSH to the hatch gateway, and optionally over Streamable HTTP with OAuth",
		Flags: append([]cli.Flag{
			&cli.StringFlag{Name: "namespace", Usage: "namespace holding the workspace Sandboxes and Users", EnvVars: []string{"HATCH_NAMESPACE"}, Required: true},
			&cli.StringFlag{Name: "listen", Usage: "address the SSH server listens on", EnvVars: []string{"HATCH_API_LISTEN"}, Value: ":2222"},
			&cli.PathFlag{Name: "host-key", Usage: "the API's SSH host private key", EnvVars: []string{"HATCH_API_HOST_KEY"}, Value: "/etc/hatch/api/ssh_host_ed25519_key"},
			&cli.PathFlag{Name: "gateway-key", Usage: "the gateway's upstream public key, the only key allowed to connect", EnvVars: []string{"HATCH_API_GATEWAY_KEY"}, Value: "/etc/hatch/api/authorized_keys"},
			&cli.PathFlag{Name: "gateway-host-key", Usage: "the gateway's SSH host public key, which each workspace's MCP key Secret pins", EnvVars: []string{"HATCH_API_GATEWAY_HOST_KEY"}, Value: "/etc/hatch/gateway/ssh_host_ed25519_key.pub"},
			&cli.PathFlag{Name: "config", Usage: "settings file rendered by the chart", EnvVars: []string{"HATCH_API_CONFIG"}, Value: "/etc/hatch/config/config.yaml"},
			&cli.PathFlag{Name: "template", Usage: "workspace Sandbox template rendered by the chart", EnvVars: []string{"HATCH_API_TEMPLATE"}, Value: "/etc/hatch/config/workspace.yaml"},
			&cli.PathFlag{Name: "build-template", Usage: "image build Job template rendered by the chart", EnvVars: []string{"HATCH_API_BUILD_TEMPLATE"}, Value: "/etc/hatch/config/build.yaml"},
			&cli.StringFlag{Name: "http-listen", Usage: "address the MCP Streamable HTTP server listens on; empty turns it off", EnvVars: []string{"HATCH_API_HTTP_LISTEN"}},
			&cli.StringFlag{Name: "mcp-url", Usage: "public URL of the MCP endpoint, such as https://hatch.example.com/mcp; the OAuth resource clients ask tokens for", EnvVars: []string{"HATCH_API_MCP_URL"}},
			&cli.StringFlag{Name: "oidc-issuer", Usage: "OpenID Connect issuer URL whose tokens the HTTP server accepts", EnvVars: []string{"HATCH_API_OIDC_ISSUER"}},
			&cli.StringFlag{Name: "oidc-audience", Usage: "audience (aud claim) every accepted token must carry", EnvVars: []string{"HATCH_API_OIDC_AUDIENCE"}},
			&cli.PathFlag{Name: "web-dir", Usage: "directory holding the built web app, served on the HTTP server with its sign-in; empty turns the web app off", EnvVars: []string{"HATCH_API_WEB_DIR"}},
			&cli.StringFlag{Name: "oidc-client-id", Usage: "OAuth client ID the web app signs in as; empty means --oidc-audience", EnvVars: []string{"HATCH_API_OIDC_CLIENT_ID"}},
			&cli.PathFlag{Name: "oidc-client-secret-file", Usage: "file holding the web app's OAuth client secret, which also seals its session cookies", EnvVars: []string{"HATCH_API_OIDC_CLIENT_SECRET_FILE"}},
			&cli.DurationFlag{Name: "restart-timeout", Usage: "how long update_workspace waits for a pod to stop before restarting it", EnvVars: []string{"HATCH_API_RESTART_TIMEOUT"}, Value: api.DefaultRestartTimeout},
		}, flags.Telemetry()...),
		Action: run,
	}
	if err := app.Run(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "hatch-api:", err)
		os.Exit(1)
	}
}

func run(c *cli.Context) error {
	log, err := flags.Logger(c)
	if err != nil {
		return err
	}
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
	gatewayHostText, err := os.ReadFile(c.Path("gateway-host-key"))
	if err != nil {
		return fmt.Errorf("read gateway host key: %w", err)
	}
	gatewayHostKey, _, _, _, err := ssh.ParseAuthorizedKey(gatewayHostText)
	if err != nil {
		return fmt.Errorf("gateway host key %s must be one public key in authorized_keys format, as ssh_host_ed25519_key.pub in hatch-gateway-keys is: %w", c.Path("gateway-host-key"), err)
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
	registry := telemetry.NewRegistry()
	service := &api.Service{
		Config:         cfg,
		Fleet:          sandbox.NewFleet(clientset, extensions, users, kube, c.String("namespace")),
		Builds:         sandbox.NewBuilds(kube, c.String("namespace")),
		Screens:        api.HTTPScreens(10 * time.Second),
		LoginPods:      sandbox.NewLoginPods(kube, c.String("namespace")),
		LoginAgent:     api.HTTPLoginAgent(5*time.Second, 45*time.Second),
		SignInAgent:    api.HTTPSignInAgent(15*time.Second, 45*time.Second),
		TaskClient:     api.HTTPTasks(90 * time.Second),
		Now:            time.Now,
		RestartTimeout: c.Duration("restart-timeout"),
		Metrics:        api.NewMetrics(registry),
		GatewayHostKey: gatewayHostKey,
	}
	registry.MustRegister(api.Inventory{Service: service, Log: log})
	sshServer := &api.SSHServer{HostKey: hostKey, Gateway: gatewayKey, Service: service, Version: version, Log: log}
	httpServer, err := newHTTPServer(c, service, cfg.CI.Rules, log)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(c.Context, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	group, ctx := errgroup.WithContext(ctx)
	sshListener, err := net.Listen("tcp", c.String("listen"))
	if err != nil {
		return fmt.Errorf("listen on %s: %w", c.String("listen"), err)
	}
	log.Info("serving MCP over SSH", "addr", sshListener.Addr().String())
	group.Go(func() error { return sshServer.Serve(ctx, sshListener) })
	group.Go(func() error {
		service.RunFollowDefaults(ctx, followInterval, log)
		return nil
	})
	if httpServer != nil {
		httpListener, err := net.Listen("tcp", c.String("http-listen"))
		if err != nil {
			return fmt.Errorf("listen on %s: %w", c.String("http-listen"), err)
		}
		log.Info("serving MCP over Streamable HTTP", "addr", httpListener.Addr().String(), "url", httpServer.Resource, "web", httpServer.Web != nil)
		group.Go(func() error { return httpServer.Serve(ctx, httpListener) })
	}
	metricsListener, err := net.Listen("tcp", c.String("metrics-listen"))
	if err != nil {
		return fmt.Errorf("listen on %s for metrics: %w", c.String("metrics-listen"), err)
	}
	telemetryServer := &telemetry.Server{Gatherer: registry, Live: telemetry.Always, Ready: telemetry.Always, Log: log}
	group.Go(func() error { return telemetryServer.Serve(ctx, metricsListener) })
	return group.Wait()
}

// newHTTPServer returns the MCP Streamable HTTP server, with the web app
// when --web-dir is set, or nil when --http-listen is empty.
func newHTTPServer(c *cli.Context, service *api.Service, rules []ci.Rule, log *slog.Logger) (*api.HTTPServer, error) {
	if c.String("http-listen") == "" {
		if c.Path("web-dir") != "" {
			return nil, errors.New("--web-dir needs --http-listen: the web app is served by the MCP HTTP server; in the chart, api.web.enabled needs api.http.enabled")
		}
		if len(rules) > 0 {
			return nil, errors.New("ci.rules need the web API, which the HTTP server serves; in the chart, api.ci.rules needs api.http.enabled and api.web.enabled")
		}
		return nil, nil
	}
	for _, name := range []string{"mcp-url", "oidc-issuer", "oidc-audience"} {
		if c.String(name) == "" {
			return nil, fmt.Errorf("--http-listen needs --%s too; the chart sets it from api.http", name)
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	web, err := newWeb(c, client)
	if err != nil {
		return nil, err
	}
	if web != nil {
		resource, err := url.Parse(c.String("mcp-url"))
		if err != nil || resource.Scheme == "" || resource.Host == "" {
			return nil, fmt.Errorf("the MCP endpoint URL %q must be absolute, such as https://hatch.example.com/mcp; the web app is served at its origin", c.String("mcp-url"))
		}
		service.AppURL = resource.Scheme + "://" + resource.Host
	}
	if len(rules) > 0 {
		if web == nil {
			return nil, errors.New("ci.rules need the web API's workspace routes; in the chart, api.ci.rules needs api.web.enabled")
		}
		if web.CI, err = newFederation(c, client, rules); err != nil {
			return nil, err
		}
	}
	return &api.HTTPServer{
		Resource: c.String("mcp-url"),
		Issuer:   c.String("oidc-issuer"),
		Verifier: &api.OIDCVerifier{Client: client, Issuer: c.String("oidc-issuer"), Audience: c.String("oidc-audience")},
		Service:  service,
		Version:  version,
		Log:      log,
		Web:      web,
	}, nil
}

// newFederation trusts the CI identity tokens rules match. Each token's
// audience must be the origin of --mcp-url, such as https://hatch.example.com.
func newFederation(c *cli.Context, client *http.Client, rules []ci.Rule) (*api.Federation, error) {
	for _, issuer := range ci.Issuers(rules) {
		if issuer == c.String("oidc-issuer") {
			return nil, fmt.Errorf("ci.rules trust %s, the issuer people sign in with; a CI rule must name a CI platform's issuer, such as https://token.actions.githubusercontent.com", issuer)
		}
	}
	resource, err := url.Parse(c.String("mcp-url"))
	if err != nil || resource.Scheme == "" || resource.Host == "" {
		return nil, fmt.Errorf("the MCP endpoint URL %q must be absolute, such as https://hatch.example.com/mcp; CI tokens must carry its origin as their audience", c.String("mcp-url"))
	}
	return api.NewFederation(client, resource.Scheme+"://"+resource.Host, rules), nil
}

// newWeb returns the web app, or nil when --web-dir is empty.
func newWeb(c *cli.Context, client *http.Client) (*api.Web, error) {
	if c.Path("web-dir") == "" {
		return nil, nil
	}
	if c.Path("oidc-client-secret-file") == "" {
		return nil, errors.New("--web-dir needs --oidc-client-secret-file, the OAuth client's secret; in the chart, set api.web.clientSecret.name to the Secret holding it")
	}
	secret, err := os.ReadFile(c.Path("oidc-client-secret-file"))
	if err != nil {
		return nil, fmt.Errorf("read the OAuth client secret: %w", err)
	}
	clientID := c.String("oidc-client-id")
	if clientID == "" {
		clientID = c.String("oidc-audience")
	}
	return &api.Web{
		Dir:          c.Path("web-dir"),
		ClientID:     clientID,
		ClientSecret: bytes.TrimSpace(secret),
		Provider:     &api.OIDCVerifier{Client: client, Issuer: c.String("oidc-issuer"), Audience: clientID},
		Client:       client,
	}, nil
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
