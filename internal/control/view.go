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

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/idle"
)

const (
	StateRunning   = "running"
	StateStarting  = "starting"
	StateSuspended = "suspended"
	StateExpired   = "expired"
)

// Workspace is what the tools report about one workspace.
type Workspace struct {
	Egress *hatchv1alpha1.Egress `json:"egress,omitempty" jsonschema:"the only domains the workspace reaches; absent when it has no allow list"`

	Name                string            `json:"name"`
	State               string            `json:"state" jsonschema:"running, starting, suspended or expired"`
	Image               string            `json:"image"`
	FollowsDefault      bool              `json:"followsDefault" jsonschema:"runs hatch's default image, the latest release hatch runs, and moves to each new one; false when it keeps an image it was given"`
	UpdatePending       bool              `json:"updatePending,omitempty" jsonschema:"its pod still runs older images than it is set to. It starts on the new ones when it next starts or wakes, and a running workspace restarts onto them once it has been idle a while; update_workspace or sleep and wake apply them now"`
	Size                string            `json:"size,omitempty" jsonschema:"size name, or empty when the limits match no size"`
	Requests            Amounts           `json:"requests" jsonschema:"CPU and memory the scheduler reserves for the workspace's containers"`
	Limits              Amounts           `json:"limits" jsonschema:"most CPU and memory the workspace's containers may use; your quota counts these"`
	Disk                string            `json:"disk" jsonschema:"total size of the workspace's volumes; your quota counts this"`
	GPU                 int64             `json:"gpu,omitempty" jsonschema:"GPUs the workspace has; your quota counts these"`
	Since               *time.Time        `json:"since,omitempty" jsonschema:"when the workspace became running, suspended or expired; absent while it starts"`
	Arch                string            `json:"arch,omitempty" jsonschema:"CPU architecture the workspace is pinned to, amd64 or arm64; empty when it runs on any node"`
	ExpiresAt           *time.Time        `json:"expiresAt,omitempty"`
	DeletedAt           *time.Time        `json:"deletedAt,omitempty" jsonschema:"when it is deleted, home directory included: spawn_agent made it. update_workspace with ttl 0 keeps it"`
	Group               string            `json:"group,omitempty" jsonschema:"the group whose tasks start_task sends here"`
	IdleTimeout         string            `json:"idleTimeout,omitempty" jsonschema:"how long it may stay unused before it sleeps, or never; absent when it follows the chart's timeout"`
	Docker              bool              `json:"docker" jsonschema:"runs a Docker daemon of its own"`
	Desktop             bool              `json:"desktop" jsonschema:"runs a desktop: GUI apps open on its display, screenshot_workspace shows it"`
	Requested           bool              `json:"requested" jsonschema:"claimed from a warm pool and deleted when its ttl ends"`
	RemoteControl       []string          `json:"remoteControl,omitempty" jsonschema:"harnesses whose Remote Control the workspace runs"`
	RemoteControlStatus map[string]string `json:"remoteControlStatus,omitempty" jsonschema:"each Remote Control harness's state while the workspace runs: waiting-login, starting, connected or failed"`
	InUse               []idle.Use        `json:"inUse,omitempty" jsonschema:"what kept the running workspace from sleeping when the idler last looked, about a minute ago: ssh, process, remote-control (someone drives an agent through it) or task; empty when idle"`
	Repo                string            `json:"repo,omitempty" jsonschema:"git repository the workspace clones into ~/work/<repoDir> when it first starts"`
	Branch              string            `json:"branch,omitempty"`
	RepoDir             string            `json:"repoDir,omitempty" jsonschema:"folder under ~/work the repository is cloned to"`
	Setup               string            `json:"setup,omitempty" jsonschema:"shell command the workspace runs once in the clone, or in ~/work without one"`
	SetupStatus         string            `json:"setupStatus,omitempty" jsonschema:"while the workspace runs, how its repo and setup command are going: cloning, clone-failed, setting-up, setup-failed or ready. A failure's output is in ~/.local/state/hatch/setup.log and the workspace's log; hatch-setup over SSH, or a restart, tries again"`
	SSH                 string            `json:"ssh" jsonschema:"command that opens a shell in the workspace"`
	Preview             string            `json:"preview,omitempty" jsonschema:"address of a server you run in the workspace, with PORT for its port, such as 3000. Only its owner, signed in to hatch, can open it"`
	SSHConfig           string            `json:"sshConfig,omitempty" jsonschema:"~/.ssh/config entry for the workspace; set IdentityFile to the key you registered with hatch"`
	Change              Change            `json:"change,omitempty" jsonschema:"what update_workspace did to the running pod: resized (CPU and memory changed in place; processes kept running) or restarted (the pod started again with the change). Absent when the pod was left alone"`
	RestartReason       string            `json:"restartReason,omitempty" jsonschema:"why update_workspace restarted the pod for a new size instead of resizing it in place"`
}

type Amounts struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

func amounts(c Compute) Amounts {
	return Amounts{CPU: c.CPU.String(), Memory: c.Memory.String()}
}

func (c Config) View(sb *agentsv1beta1.Sandbox) Workspace {
	r := c.ResourcesOf(sb.Spec.SandboxBlueprint)
	remoteControl := RemoteControlOf(sb)
	w := Workspace{
		Name:           sb.Name,
		State:          State(sb),
		Since:          Since(sb),
		Requests:       amounts(containerTotal(sb.Spec.SandboxBlueprint, request)),
		Limits:         Amounts{CPU: r.CPU.String(), Memory: r.Memory.String()},
		Disk:           r.Storage.String(),
		GPU:            r.GPU,
		Arch:           string(ArchOf(sb)),
		Requested:      Requested(sb),
		Group:          GroupOf(sb),
		IdleTimeout:    sb.Annotations[idle.TimeoutAnnotation],
		FollowsDefault: c.FollowsDefault(sb),
		Docker:         Docker.In(sb),
		Desktop:        Desktop.In(sb),
		RemoteControl:  remoteControl,
		Egress:         egressView(sb),
		Preview:        c.Previews.URL(sb.Name),
		SSH:            fmt.Sprintf("ssh -p %d %s@%s", c.Gateway.Port, sb.Name, c.Gateway.Host),
	}
	if status := idle.ParseRemoteControlStatus(remoteControl, sb.Annotations[idle.RemoteControlStatusAnnotation]); len(status) > 0 {
		w.RemoteControlStatus = status
	}
	w.UpdatePending = c.DefaultPending(sb)
	if w.State == StateRunning {
		w.InUse = idle.ParseUses(sb.Annotations[idle.InUseAnnotation])
		w.UpdatePending = w.UpdatePending || sb.Annotations[idle.UpdatePendingAnnotation] == idle.Yes
	}
	if setup := SetupOf(sb); setup.Prepares() {
		w.Repo, w.Branch, w.RepoDir, w.Setup = setup.Repo, setup.Branch, setup.Dir, setup.Command
		w.SetupStatus = idle.ParseSetupStatus(sb.Annotations[idle.SetupStatusAnnotation])
	}
	if t := sb.Spec.ShutdownTime; t != nil {
		at := t.UTC()
		w.ExpiresAt = &at
	}
	w.DeletedAt = deletedAt(sb)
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
	w.SSHConfig = c.SSHConfigEntry(sb.Name, "~/.ssh/id_ed25519")
	return w
}

// SSHConfigEntry is the ~/.ssh/config entry that reaches workspace name with
// the key at identityFile.
func (c Config) SSHConfigEntry(name, identityFile string) string {
	return strings.Join([]string{
		"Host " + name,
		"  HostName " + c.Gateway.Host,
		fmt.Sprintf("  Port %d", c.Gateway.Port),
		"  User " + name,
		"  IdentitiesOnly yes",
		"  IdentityFile " + identityFile,
		"",
	}, "\n")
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

// Since is when sb entered the state State reports. A starting workspace has
// none: its Ready condition last changed when it stopped.
func Since(sb *agentsv1beta1.Sandbox) *time.Time {
	var c *metav1.Condition
	switch State(sb) {
	case StateRunning, StateExpired:
		c = meta.FindStatusCondition(sb.Status.Conditions, string(agentsv1beta1.SandboxConditionReady))
	case StateSuspended:
		c = meta.FindStatusCondition(sb.Status.Conditions, string(agentsv1beta1.SandboxConditionSuspended))
		if c != nil && c.Status != metav1.ConditionTrue {
			c = nil
		}
	}
	if c == nil || c.LastTransitionTime.IsZero() {
		return nil
	}
	at := c.LastTransitionTime.UTC()
	return &at
}

// StoppedSince reports whether the controller has seen generation of a
// suspended workspace and found its pod gone, so a pod template saved in that
// generation takes effect when it resumes. A Suspended condition from an
// older generation may predate the pod the controller made on the last wake.
func StoppedSince(generation int64) func(*agentsv1beta1.Sandbox) bool {
	return func(sb *agentsv1beta1.Sandbox) bool {
		c := meta.FindStatusCondition(sb.Status.Conditions, string(agentsv1beta1.SandboxConditionSuspended))
		return c != nil && c.Status == metav1.ConditionTrue && c.ObservedGeneration >= generation
	}
}

func (c Config) sizeOf(r corev1.ResourceRequirements) string {
	for _, name := range c.SizeNames() {
		s := c.Sizes[name]
		if r.Limits.Cpu().Cmp(s.Limits.CPU) == 0 && r.Limits.Memory().Cmp(s.Limits.Memory) == 0 && c.gpuOf(r) == s.GPU {
			return name
		}
	}
	return ""
}

func (c Config) gpuOf(r corev1.ResourceRequirements) int64 {
	if c.GPU.Resource == "" {
		return 0
	}
	gpu := limitOrRequest(r, c.GPU.Resource)
	return gpu.Value()
}

// SizeGuide lists each size's requests and limits, for the tools that take a size.
func (c Config) SizeGuide() string {
	parts := make([]string, 0, len(c.Sizes))
	for _, name := range c.SizeNames() {
		s := c.Sizes[name]
		part := fmt.Sprintf("%s requests %s CPU and %s memory, limited to %s CPU and %s memory",
			name, s.Requests.CPU.String(), s.Requests.Memory.String(), s.Limits.CPU.String(), s.Limits.Memory.String())
		switch {
		case s.GPU > 0 && c.VM(s.RuntimeClassName):
			part += fmt.Sprintf(", with %s passed through to its VM", gpus(s.GPU))
		case s.GPU > 0:
			part += fmt.Sprintf(", with %s; it runs on the node's kernel, not in a VM, and can't run Docker", gpus(s.GPU))
		}
		parts = append(parts, part)
	}
	return fmt.Sprintf("Sizes: %s. The default is %s. Quota counts the limits and GPUs.", strings.Join(parts, "; "), c.DefaultSize)
}

func gpus(n int64) string {
	if n == 1 {
		return "1 GPU"
	}
	return fmt.Sprintf("%d GPUs", n)
}

func (c Config) SizeNames() []string {
	names := make([]string, 0, len(c.Sizes))
	for name := range c.Sizes {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
