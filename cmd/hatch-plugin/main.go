package main

import (
	"fmt"
	"os"

	"github.com/tg123/sshpiper/libplugin"
	"github.com/urfave/cli/v2"
	"golang.org/x/crypto/ssh"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"

	"github.com/Harville-Labs/hatch/cmd/internal/kubeconfig"
	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/sandbox"
)

func main() {
	libplugin.CreateAndRunPluginTemplate(&libplugin.PluginTemplate{
		Name:  "hatch",
		Usage: "route SSH logins to agent-sandbox workspaces, waking suspended ones",
		Flags: []cli.Flag{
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
		},
		CreateConfig: createConfig,
	})
}

func createConfig(c *cli.Context) (*libplugin.SshPiperPluginConfig, error) {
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
	g := &gateway.Gateway{
		Sandboxes:   sandbox.New(clientset, users, c.String("namespace")),
		WakeTimeout: c.Duration("wake-timeout"),
		UpstreamKey: upstreamKey,
		API:         gateway.API{Addr: c.String("api-addr"), HostKey: apiHostKey},
	}
	return g.PluginConfig(), nil
}
