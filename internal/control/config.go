package control

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/yaml"

	"github.com/Harville-Labs/hatch/internal/ci"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	Container  = "workspace"
	HomeVolume = "home"
)

// Size is what a workspace's container requests, which the scheduler
// reserves, and what it is limited to, which quota counts.
type Size struct {
	Requests Compute
	Limits   Compute
	// GPU is how many of Settings.GPU.Resource the container requests and is limited to.
	GPU int64
	// RuntimeClassName is the pod's when GPU is set: one of Settings.GPU's classes.
	RuntimeClassName string
}

type Compute struct {
	CPU    resource.Quantity
	Memory resource.Quantity
}

// UnmarshalJSON reads a size as its limits, cpu and memory, and optional
// requests that default to those limits.
func (s *Size) UnmarshalJSON(data []byte) error {
	var v struct {
		CPU      resource.Quantity `json:"cpu"`
		Memory   resource.Quantity `json:"memory"`
		Requests struct {
			CPU    *resource.Quantity `json:"cpu"`
			Memory *resource.Quantity `json:"memory"`
		} `json:"requests"`
		GPU              int64  `json:"gpu"`
		RuntimeClassName string `json:"runtimeClassName"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return err
	}
	*s = Size{Limits: Compute{CPU: v.CPU, Memory: v.Memory}, Requests: Compute{CPU: v.CPU, Memory: v.Memory}, GPU: v.GPU, RuntimeClassName: v.RuntimeClassName}
	if v.Requests.CPU != nil {
		s.Requests.CPU = *v.Requests.CPU
	}
	if v.Requests.Memory != nil {
		s.Requests.Memory = *v.Requests.Memory
	}
	return nil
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
	// MaxRequestTTL caps the ttl a request_workspace caller may ask for.
	MaxRequestTTL metav1.Duration `json:"maxRequestTTL"`
	Gateway       Gateway         `json:"gateway"`
	// WorkspaceGateway is the gateway's in-cluster Service, which workspaces reach the MCP server through.
	WorkspaceGateway Gateway `json:"workspaceGateway"`
	// RuntimeClassName is set on every workspace and build pod; empty runs them under runc.
	RuntimeClassName string `json:"runtimeClassName"`
	GPU              GPU    `json:"gpu"`
	Builds           Builds `json:"builds"`
	Logins           Logins `json:"logins"`
	// ComputersFromWorkspaces lets an MCP session from inside a workspace
	// connect and disconnect computers, which adds and removes the User's keys.
	ComputersFromWorkspaces bool `json:"computersFromWorkspaces"`
	// Operators are the Users who may see every User and workspace and
	// sleep, wake or delete any workspace.
	Operators []string `json:"operators"`
	CI        CI       `json:"ci"`
	Egress    Egress   `json:"egress"`
	Previews  Previews `json:"previews"`

	Checkpoints Checkpoints `json:"checkpoints"`
}

// CI is who may call the API from a CI job with the job's identity token.
type CI struct {
	Rules []ci.Rule `json:"rules"`
}

// Operator reports whether the User named may act as an operator.
func (c Config) Operator(name workspace.Name) bool {
	return slices.Contains(c.Operators, string(name))
}

// GPU is how GPU sizes reach a GPU: the extended resource that counts them,
// and the RuntimeClasses a GPU size may name, which admission allows only for
// pods that request that resource.
type GPU struct {
	Resource corev1.ResourceName `json:"resource"`
	// RuntimeClassNames run a VM, such as kata-qemu-nvidia-gpu, so they may run privileged containers.
	RuntimeClassNames []string `json:"runtimeClassNames"`
	// RuncRuntimeClassNames run on the node's kernel, such as nvidia, so they may not.
	RuncRuntimeClassNames []string `json:"runcRuntimeClassNames"`
}

// VM reports whether pods under the runtime class name run in their own VM,
// so a privileged container's privilege stops at the VM's kernel.
func (c Config) VM(name string) bool {
	return name != "" && (name == c.RuntimeClassName || slices.Contains(c.GPU.RuntimeClassNames, name))
}

func (c Config) runtimeClassOf(s Size) string {
	if s.GPU > 0 {
		return s.RuntimeClassName
	}
	return c.RuntimeClassName
}

type Images struct {
	Allowed []string `json:"allowed"`
	// BuildBase is the repository every build_image Dockerfile builds on.
	BuildBase string `json:"buildBase"`
	// BuildRepository is where build_image pushes; empty turns builds off.
	BuildRepository string `json:"buildRepository"`
	// PushSecret is the docker-config Secret that pushes to BuildRepository and pulls from it.
	PushSecret string `json:"pushSecret"`
}

type Builds struct {
	// Wait is how long build_image and build_status wait for a build to finish.
	Wait metav1.Duration `json:"wait"`
	// InsecureRegistry reaches the build repository's registry over plain HTTP.
	InsecureRegistry bool `json:"insecureRegistry"`
}

type Config struct {
	Settings
	Template agentsv1beta1.Sandbox
	Build    batchv1.Job
}

// ParseConfig parses the chart's settings file, workspace template and build
// Job template, and refuses them when the API could not use them.
func ParseConfig(settings, template, build []byte) (Config, error) {
	var c Config
	if err := yaml.UnmarshalStrict(settings, &c.Settings); err != nil {
		return Config{}, fmt.Errorf("parse settings: %w", err)
	}
	if err := yaml.UnmarshalStrict(template, &c.Template); err != nil {
		return Config{}, fmt.Errorf("parse workspace template: %w", err)
	}
	if err := yaml.UnmarshalStrict(build, &c.Build); err != nil {
		return Config{}, fmt.Errorf("parse build template: %w", err)
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c *Config) validate() error {
	var errs []error
	if len(c.Images.Allowed) == 0 {
		errs = append(errs, errors.New("images.allowed is empty, so no workspace could be created; list at least one image or repository"))
	}
	if len(c.Sizes) == 0 {
		errs = append(errs, errors.New("sizes is empty; define at least one size with cpu and memory"))
	}
	for _, name := range c.SizeNames() {
		errs = append(errs, validateSize(name, c.Sizes[name])...)
		errs = append(errs, c.validateGPU(name, c.Sizes[name])...)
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
	if c.MaxRequestTTL.Duration < c.RequestTTL.Duration {
		errs = append(errs, fmt.Errorf("maxRequestTTL %s must be at least requestTTL %s", c.MaxRequestTTL.Duration, c.RequestTTL.Duration))
	}
	if c.Gateway.Host == "" || c.Gateway.Port < 1 || c.Gateway.Port > 65535 {
		errs = append(errs, errors.New("gateway needs a host and a port between 1 and 65535"))
	}
	if c.WorkspaceGateway.Host == "" || c.WorkspaceGateway.Port < 1 || c.WorkspaceGateway.Port > 65535 {
		errs = append(errs, errors.New("workspaceGateway needs the gateway Service's in-cluster host and a port between 1 and 65535"))
	}
	if c.Checkpoints.On() && c.Checkpoints.MaxPerUser < 1 {
		errs = append(errs, errors.New("checkpoints.maxPerUser must be at least 1"))
	}
	if d := c.Previews.Domain; d != "" && len(validation.IsDNS1123Subdomain(d)) > 0 {
		errs = append(errs, fmt.Errorf("previews.domain %q must be a lowercase domain name, such as preview.example.com", d))
	}
	spec := c.Template.Spec
	if !slices.ContainsFunc(spec.PodTemplate.Spec.Containers, func(ct corev1.Container) bool { return ct.Name == Container }) {
		errs = append(errs, fmt.Errorf("the workspace template has no container named %q", Container))
	}
	if !slices.ContainsFunc(spec.VolumeClaimTemplates, func(v agentsv1beta1.PersistentVolumeClaimTemplate) bool { return v.Name == HomeVolume }) {
		errs = append(errs, fmt.Errorf("the workspace template has no volumeClaimTemplate named %q", HomeVolume))
	}
	for _, s := range sidecars {
		if !s.In(&c.Template) {
			errs = append(errs, fmt.Errorf("the workspace template has no container named %q, so the %s option couldn't work", s.Container, s.Container))
		}
	}
	if spec.PodTemplate.ObjectMeta.Labels[workspace.Label] != "true" {
		errs = append(errs, fmt.Errorf("the workspace template's pod must be labeled %s=true", workspace.Label))
	}
	for _, name := range c.Operators {
		if _, err := workspace.ParseName(name); err != nil {
			errs = append(errs, fmt.Errorf("operators: %q isn't a User name: %w", name, err))
		}
	}
	errs = append(errs, ci.Validate(c.CI.Rules)...)
	errs = append(errs, c.Logins.validate()...)
	errs = append(errs, c.Egress.validate())
	return errors.Join(append(errs, c.validateBuilds()...)...)
}

func validateSize(name string, s Size) []error {
	if s.Limits.CPU.Sign() <= 0 || s.Limits.Memory.Sign() <= 0 {
		return []error{fmt.Errorf("size %q needs a positive cpu and memory", name)}
	}
	var errs []error
	check := func(kind string, request, limit resource.Quantity) {
		switch {
		case request.Sign() <= 0:
			errs = append(errs, fmt.Errorf("size %q: requests.%s must be positive; leave it out to request the limit", name, kind))
		case request.Cmp(limit) > 0:
			errs = append(errs, fmt.Errorf("size %q: requests.%s %s is above its %s limit %s; set requests.%s to %s or less", name, kind, request.String(), kind, limit.String(), kind, limit.String()))
		}
	}
	check("cpu", s.Requests.CPU, s.Limits.CPU)
	check("memory", s.Requests.Memory, s.Limits.Memory)
	return errs
}

func (c Config) validateGPU(name string, s Size) []error {
	classes := slices.Concat(c.GPU.RuntimeClassNames, c.GPU.RuncRuntimeClassNames)
	switch {
	case s.GPU < 0:
		return []error{fmt.Errorf("size %q: gpu must be 0 or more", name)}
	case s.GPU == 0 && s.RuntimeClassName != "":
		return []error{fmt.Errorf("size %q names runtimeClassName %s without a gpu; only GPU sizes name a RuntimeClass, the rest run under runtimeClassName", name, s.RuntimeClassName)}
	case s.GPU == 0:
		return nil
	case c.GPU.Resource == "":
		return []error{fmt.Errorf("size %q asks for a gpu, but gpu.resource is empty; set it to the GPU's extended resource, such as nvidia.com/gpu", name)}
	case !slices.Contains(classes, s.RuntimeClassName):
		return []error{fmt.Errorf("size %q asks for a gpu under runtimeClassName %q, which is not one of the GPU RuntimeClasses %v; add it to isolation.gpuRuntimeClassNames or isolation.runcGPURuntimeClassNames", name, s.RuntimeClassName, classes)}
	}
	return nil
}

func (c Config) validateBuilds() []error {
	var errs []error
	if c.Builds.Wait.Duration <= 0 {
		errs = append(errs, errors.New("builds.wait must be a positive duration such as 50s"))
	}
	pod := c.Build.Spec.Template.Spec
	if !slices.ContainsFunc(pod.InitContainers, func(ct corev1.Container) bool { return ct.Name == BuildContainer }) {
		errs = append(errs, fmt.Errorf("the build template has no init container named %q", BuildContainer))
	}
	if !slices.ContainsFunc(pod.Containers, func(ct corev1.Container) bool { return ct.Name == PushContainer }) {
		errs = append(errs, fmt.Errorf("the build template has no container named %q", PushContainer))
	}
	if !slices.ContainsFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Name == pushSecretVolume && v.Secret != nil }) {
		errs = append(errs, fmt.Errorf("the build template has no Secret volume named %q", pushSecretVolume))
	}
	if c.Images.BuildRepository == "" {
		return errs
	}
	if hasTagOrDigest(c.Images.BuildRepository) {
		errs = append(errs, fmt.Errorf("images.buildRepository %q must be a repository without a tag or digest", c.Images.BuildRepository))
	}
	if c.Images.BuildBase == "" || hasTagOrDigest(c.Images.BuildBase) {
		errs = append(errs, errors.New("images.buildBase must name the workspace base image's repository, without a tag or digest"))
	}
	if c.Images.PushSecret == "" {
		errs = append(errs, errors.New("images.pushSecret must name a kubernetes.io/dockerconfigjson Secret that can push to images.buildRepository"))
	}
	return errs
}

// TemplateImage is the workspace container's image in the chart's template:
// hatch's own workspace image, pinned to the release.
func (c Config) TemplateImage() string {
	for _, ct := range c.Template.Spec.PodTemplate.Spec.Containers {
		if ct.Name == Container {
			return ct.Image
		}
	}
	return ""
}
