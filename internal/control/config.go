package control

import (
	"errors"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/yaml"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	Container  = "workspace"
	HomeVolume = "home"
)

type Size struct {
	CPU    resource.Quantity `json:"cpu"`
	Memory resource.Quantity `json:"memory"`
}

type Gateway struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// Settings is the API's config file, rendered by the chart from its values.
type Settings struct {
	Images      Images            `json:"images"`
	Sizes       map[string]Size   `json:"sizes"`
	DefaultSize string            `json:"defaultSize"`
	Disk        resource.Quantity `json:"disk"`
	RequestTTL  metav1.Duration   `json:"requestTTL"`
	Gateway     Gateway           `json:"gateway"`
	// RuntimeClassName is set on every workspace pod; empty runs them under runc.
	RuntimeClassName string `json:"runtimeClassName"`
}

type Images struct {
	Allowed []string `json:"allowed"`
}

type Config struct {
	Settings
	Template agentsv1beta1.Sandbox
}

// ParseConfig parses the chart's settings file and workspace template, and
// refuses either when the API could not build a workspace from them.
func ParseConfig(settings, template []byte) (Config, error) {
	var c Config
	if err := yaml.UnmarshalStrict(settings, &c.Settings); err != nil {
		return Config{}, fmt.Errorf("parse settings: %w", err)
	}
	if err := yaml.UnmarshalStrict(template, &c.Template); err != nil {
		return Config{}, fmt.Errorf("parse workspace template: %w", err)
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) validate() error {
	var errs []error
	if len(c.Images.Allowed) == 0 {
		errs = append(errs, errors.New("images.allowed is empty, so no workspace could be created; list at least one image or repository"))
	}
	if len(c.Sizes) == 0 {
		errs = append(errs, errors.New("sizes is empty; define at least one size with cpu and memory"))
	}
	for name, s := range c.Sizes {
		if s.CPU.Sign() <= 0 || s.Memory.Sign() <= 0 {
			errs = append(errs, fmt.Errorf("size %q needs a positive cpu and memory", name))
		}
	}
	if _, ok := c.Sizes[c.DefaultSize]; !ok {
		errs = append(errs, fmt.Errorf("defaultSize %q is not one of sizes", c.DefaultSize))
	}
	if c.Disk.Sign() <= 0 {
		errs = append(errs, errors.New("disk must be a positive quantity such as 10Gi"))
	}
	if c.RequestTTL.Duration <= 0 {
		errs = append(errs, errors.New("requestTTL must be a positive duration such as 1h"))
	}
	if c.Gateway.Host == "" || c.Gateway.Port < 1 || c.Gateway.Port > 65535 {
		errs = append(errs, errors.New("gateway needs a host and a port between 1 and 65535"))
	}
	spec := c.Template.Spec
	if !slices.ContainsFunc(spec.PodTemplate.Spec.Containers, func(ct corev1.Container) bool { return ct.Name == Container }) {
		errs = append(errs, fmt.Errorf("the workspace template has no container named %q", Container))
	}
	if !slices.ContainsFunc(spec.VolumeClaimTemplates, func(v agentsv1beta1.PersistentVolumeClaimTemplate) bool { return v.Name == HomeVolume }) {
		errs = append(errs, fmt.Errorf("the workspace template has no volumeClaimTemplate named %q", HomeVolume))
	}
	if !HasDocker(&c.Template) {
		errs = append(errs, fmt.Errorf("the workspace template has no container named %q, so the docker option couldn't work", DockerContainer))
	}
	if spec.PodTemplate.ObjectMeta.Labels[workspace.Label] != "true" {
		errs = append(errs, fmt.Errorf("the workspace template's pod must be labeled %s=true", workspace.Label))
	}
	return errors.Join(errs...)
}
