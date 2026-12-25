package control

import (
	"errors"
	"fmt"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	extensionsv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrRequested  = errors.New("a workspace requested from a warm pool can't be changed; request a new one instead")
	ErrPrivileged = errors.New("a Docker daemon runs privileged, which admission allows only in a VM")
)

// Owns reports whether sb is a workspace owned by owner. Every tool treats a
// Sandbox it doesn't own as missing, so other users' workspaces stay invisible.
func Owns(sb *agentsv1beta1.Sandbox, owner workspace.Name) bool {
	return sb != nil && sb.Labels[workspace.Label] == "true" && sb.Labels[workspace.OwnerLabel] == string(owner)
}

func OwnerLabels(owner workspace.Name) map[string]string {
	return map[string]string{workspace.Label: "true", workspace.OwnerLabel: string(owner)}
}

// Requested reports whether sb was claimed from a warm pool.
func Requested(sb *agentsv1beta1.Sandbox) bool {
	return sb.Labels[extensionsv1beta1.SandboxIDLabel] != ""
}

// Render builds the Sandbox for a new workspace from the chart's template.
func (c Config) Render(owner workspace.Name, in Create, now time.Time) *agentsv1beta1.Sandbox {
	sb := c.Template.DeepCopy()
	sb.ObjectMeta = metav1.ObjectMeta{Name: string(in.Name), Labels: sb.Labels}
	if sb.Labels == nil {
		sb.Labels = map[string]string{}
	}
	if sb.Spec.PodTemplate.ObjectMeta.Labels == nil {
		sb.Spec.PodTemplate.ObjectMeta.Labels = map[string]string{}
	}
	for k, v := range OwnerLabels(owner) {
		sb.Labels[k] = v
		sb.Spec.PodTemplate.ObjectMeta.Labels[k] = v
	}
	withEnv(sb, owner)
	withSetup(sb, in.Setup)
	withArch(&sb.Spec.PodTemplate.Spec, in.Arch)
	sb.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeRunning
	for _, s := range sidecars {
		if !slices.ContainsFunc(in.Sidecars, func(w Sidecar) bool { return w.Container == s.Container }) {
			s.removeFrom(sb)
		}
	}
	for i := range sb.Spec.VolumeClaimTemplates {
		v := &sb.Spec.VolumeClaimTemplates[i]
		if v.Name == HomeVolume {
			v.Spec.Resources.Requests = withQuantity(v.Spec.Resources.Requests, corev1.ResourceStorage, in.Disk)
		}
	}
	c.apply(sb, Update{Image: defaultTo(in.Image, ImageDefault), PullSecret: in.PullSecret, Size: &in.Size, TTL: in.TTL, SetTTL: true, IdleTimeout: in.IdleTimeout, RemoteControl: in.RemoteControl, SetRemoteControl: true, SignInToken: in.SignInToken, Egress: in.Egress}, now)
	return sb
}

// Runnable refuses a workspace whose pod admission would refuse for a
// privileged container outside a VM runtime class, such as Docker on a GPU
// size that runs under runc.
func (c Config) Runnable(sb *agentsv1beta1.Sandbox) error {
	pod := sb.Spec.PodTemplate.Spec
	name := ""
	if pod.RuntimeClassName != nil {
		name = *pod.RuntimeClassName
	}
	if c.VM(name) || !slices.ContainsFunc(pod.Containers, privileged) {
		return nil
	}
	if name == "" {
		return fmt.Errorf("%w, and this cluster runs workspaces under runc; ask without docker", ErrPrivileged)
	}
	return fmt.Errorf("%w, and RuntimeClass %s runs on the node's kernel; pick a size without a GPU or ask without docker", ErrPrivileged, name)
}

func privileged(ct corev1.Container) bool {
	return ct.SecurityContext != nil && ct.SecurityContext.Privileged != nil && *ct.SecurityContext.Privileged
}

// Apply returns sb with the update's fields changed. It changes the pod
// template only; the pod picks it up the next time it starts.
func (c Config) Apply(sb *agentsv1beta1.Sandbox, u Update, now time.Time) *agentsv1beta1.Sandbox {
	sb = sb.DeepCopy()
	c.apply(sb, u, now)
	return sb
}

func (c Config) apply(sb *agentsv1beta1.Sandbox, u Update, now time.Time) {
	switch u.Image {
	case "":
	case ImageDefault:
		c.followDefault(sb)
	default:
		c.pin(sb, u.Image)
	}
	for i := range sb.Spec.PodTemplate.Spec.Containers {
		ct := &sb.Spec.PodTemplate.Spec.Containers[i]
		if ct.Name != Container {
			continue
		}
		if u.Size != nil {
			ct.Resources = c.sized(ct.Resources, *u.Size)
		}
	}
	if u.SetTTL {
		sb.Spec.Lifecycle = lifecycle(u.TTL, now)
		if _, spawned := SpawnedOf(sb); spawned {
			deleteAtShutdown(sb)
		}
	}
	switch u.IdleTimeout {
	case "":
	case IdleTimeoutDefault:
		delete(sb.Annotations, idle.TimeoutAnnotation)
	default:
		if sb.Annotations == nil {
			sb.Annotations = map[string]string{}
		}
		sb.Annotations[idle.TimeoutAnnotation] = u.IdleTimeout
	}
	if u.SetRemoteControl {
		withRemoteControl(sb, u.RemoteControl)
	}
	withSignIn(sb, u.SignInToken)
	c.withEgress(sb, u.Egress)
	pod := &sb.Spec.PodTemplate.Spec
	if u.Size != nil {
		pod.RuntimeClassName = nil
		if name := c.runtimeClassOf(*u.Size); name != "" {
			pod.RuntimeClassName = &name
		}
	}
	if u.PullSecret != "" && !slices.Contains(pod.ImagePullSecrets, corev1.LocalObjectReference{Name: u.PullSecret}) {
		pod.ImagePullSecrets = append(pod.ImagePullSecrets, corev1.LocalObjectReference{Name: u.PullSecret})
	}
	c.withLogins(sb)
	withEgressGate(sb)
}

func (c Config) sized(r corev1.ResourceRequirements, s Size) corev1.ResourceRequirements {
	r = *r.DeepCopy()
	r.Requests = withQuantity(r.Requests, corev1.ResourceCPU, s.Requests.CPU)
	r.Requests = withQuantity(r.Requests, corev1.ResourceMemory, s.Requests.Memory)
	r.Limits = withQuantity(r.Limits, corev1.ResourceCPU, s.Limits.CPU)
	r.Limits = withQuantity(r.Limits, corev1.ResourceMemory, s.Limits.Memory)
	if gpu := c.GPU.Resource; gpu != "" {
		delete(r.Requests, gpu)
		delete(r.Limits, gpu)
		if s.GPU > 0 {
			r.Requests = withQuantity(r.Requests, gpu, *resource.NewQuantity(s.GPU, resource.DecimalSI))
			r.Limits = withQuantity(r.Limits, gpu, *resource.NewQuantity(s.GPU, resource.DecimalSI))
		}
	}
	return r
}

func lifecycle(ttl time.Duration, now time.Time) agentsv1beta1.Lifecycle {
	if ttl <= 0 {
		return agentsv1beta1.Lifecycle{}
	}
	retain := agentsv1beta1.ShutdownPolicyRetain
	at := metav1.NewTime(now.Add(ttl).Truncate(time.Second))
	return agentsv1beta1.Lifecycle{ShutdownTime: &at, ShutdownPolicy: &retain}
}

func withQuantity(l corev1.ResourceList, name corev1.ResourceName, q resource.Quantity) corev1.ResourceList {
	l = l.DeepCopy()
	if l == nil {
		l = corev1.ResourceList{}
	}
	l[name] = q
	return l
}

// Claim builds the SandboxClaim that takes a workspace from pool for owner and
// deletes it when ttl ends.
func Claim(owner workspace.Name, in Request, now time.Time) *extensionsv1beta1.SandboxClaim {
	at := metav1.NewTime(now.Add(in.TTL).Truncate(time.Second))
	return &extensionsv1beta1.SandboxClaim{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: string(owner) + "-",
			Labels:       map[string]string{workspace.OwnerLabel: string(owner)},
		},
		Spec: extensionsv1beta1.SandboxClaimSpec{
			WarmPoolRef: extensionsv1beta1.SandboxWarmPoolRef{Name: string(in.Pool)},
			Lifecycle:   &extensionsv1beta1.Lifecycle{ShutdownTime: &at, ShutdownPolicy: extensionsv1beta1.ShutdownPolicyDelete},
		},
	}
}
