package control

import (
	"fmt"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

const (
	StateRunning   = "running"
	StateStarting  = "starting"
	StateSuspended = "suspended"
	StateExpired   = "expired"
)

// Workspace is what the tools report about one workspace.
type Workspace struct {
	Name      string     `json:"name"`
	State     string     `json:"state" jsonschema:"running, starting, suspended or expired"`
	Image     string     `json:"image"`
	Size      string     `json:"size,omitempty" jsonschema:"size name, or empty when the limits match no size"`
	CPU       string     `json:"cpu"`
	Memory    string     `json:"memory"`
	Disk      string     `json:"disk"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	Docker    bool       `json:"docker" jsonschema:"runs a Docker daemon of its own"`
	Requested bool       `json:"requested" jsonschema:"claimed from a warm pool and deleted when its ttl ends"`
	SSH       string     `json:"ssh" jsonschema:"command that opens a shell in the workspace"`
	SSHConfig string     `json:"sshConfig,omitempty" jsonschema:"~/.ssh/config entry for the workspace; set IdentityFile to the key you registered with hatch"`
}

func (c Config) View(sb *agentsv1beta1.Sandbox) Workspace {
	r := ResourcesOf(sb.Spec.SandboxBlueprint)
	w := Workspace{
		Name:      sb.Name,
		State:     State(sb),
		CPU:       r.CPU.String(),
		Memory:    r.Memory.String(),
		Disk:      r.Storage.String(),
		Requested: Requested(sb),
		Docker:    HasDocker(sb),
		SSH:       fmt.Sprintf("ssh -p %d %s@%s", c.Gateway.Port, sb.Name, c.Gateway.Host),
	}
	if t := sb.Spec.ShutdownTime; t != nil {
		at := t.UTC()
		w.ExpiresAt = &at
	}
	if i := slices.IndexFunc(sb.Spec.PodTemplate.Spec.Containers, func(ct corev1.Container) bool { return ct.Name == Container }); i >= 0 {
		ct := sb.Spec.PodTemplate.Spec.Containers[i]
		w.Image = ct.Image
		w.Size = c.sizeOf(ct.Resources)
	}
	return w
}

// Detail is View plus the ~/.ssh/config entry. IdentitiesOnly matters: a
// client that offers several keys can't wake a suspended workspace.
func (c Config) Detail(sb *agentsv1beta1.Sandbox) Workspace {
	w := c.View(sb)
	w.SSHConfig = strings.Join([]string{
		"Host " + sb.Name,
		"  HostName " + c.Gateway.Host,
		fmt.Sprintf("  Port %d", c.Gateway.Port),
		"  User " + sb.Name,
		"  IdentitiesOnly yes",
		"  IdentityFile ~/.ssh/id_ed25519",
		"",
	}, "\n")
	return w
}

func State(sb *agentsv1beta1.Sandbox) string {
	ready := meta.FindStatusCondition(sb.Status.Conditions, string(agentsv1beta1.SandboxConditionReady))
	switch {
	case ready != nil && ready.Status == metav1.ConditionFalse && ready.Reason == agentsv1beta1.SandboxReasonExpired:
		return StateExpired
	case sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended:
		return StateSuspended
	case ready != nil && ready.Status == metav1.ConditionTrue:
		return StateRunning
	default:
		return StateStarting
	}
}

// Stopped reports whether a suspended workspace's pod is gone, so a new pod
// template takes effect when it resumes.
func Stopped(sb *agentsv1beta1.Sandbox) bool {
	return meta.IsStatusConditionTrue(sb.Status.Conditions, string(agentsv1beta1.SandboxConditionSuspended))
}

func (c Config) sizeOf(r corev1.ResourceRequirements) string {
	for _, name := range c.SizeNames() {
		s := c.Sizes[name]
		if r.Limits.Cpu().Cmp(s.CPU) == 0 && r.Limits.Memory().Cmp(s.Memory) == 0 {
			return name
		}
	}
	return ""
}

func (c Config) SizeNames() []string {
	names := make([]string, 0, len(c.Sizes))
	for name := range c.Sizes {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
