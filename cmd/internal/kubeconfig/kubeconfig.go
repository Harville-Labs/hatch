// Package kubeconfig finds the Kubernetes client config for hatch's binaries.
package kubeconfig

import (
	"errors"
	"fmt"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Load uses the in-cluster service account, or KUBECONFIG outside a cluster.
func Load() (*rest.Config, error) {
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
