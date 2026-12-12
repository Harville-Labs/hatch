package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/tg123/sshpiper/libplugin"
	"github.com/urfave/cli/v2"
	"golang.org/x/crypto/ssh"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned"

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
			&cli.PathFlag{
				Name:    "workspace-host-key",
				Usage:   "public host key every workspace presents, in authorized_keys format",
				EnvVars: []string{"HATCH_WORKSPACE_HOST_KEY"},
				Value:   "/etc/hatch/gateway/workspace_host_key.pub",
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
	hostKeyText, err := os.ReadFile(c.Path("workspace-host-key"))
	if err != nil {
		return nil, fmt.Errorf("read workspace host key: %w", err)
	}
	hostKey, _, _, _, err := ssh.ParseAuthorizedKey(hostKeyText)
	if err != nil {
		return nil, fmt.Errorf("workspace host key %s must be one public key in authorized_keys format: %w", c.Path("workspace-host-key"), err)
	}
	restConfig, err := kubeConfig()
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
		HostKey:     hostKey,
	}
	return g.PluginConfig(), nil
}

func kubeConfig() (*rest.Config, error) {
	config, err := rest.InClusterConfig()
	if !errors.Is(err, rest.ErrNotInCluster) {
		return config, err
	}
	config, err = clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("not running in a cluster, and no kubeconfig found (set KUBECONFIG): %w", err)
	}
	return config, nil
}
