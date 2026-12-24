package control

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/egress"
)

const (
	// EgressAnnotation holds a limited workspace's allow list, joined by
	// commas. The egress proxy reads it from the Sandbox.
	EgressAnnotation = "hatch.harville.dev/egress-allow"
	// EgressLabel on a pod puts it under the NetworkPolicy that opens only
	// the gateway and the egress proxy.
	EgressLabel   = "hatch.harville.dev/egress"
	EgressLimited = "limited"

	egressVolume    = "egress-ca"
	egressDir       = "/etc/hatch/egress"
	egressConfigMap = "hatch-egress-ca"
	egressBundle    = ".local/state/hatch/egress-ca.crt"
	egressEnvList   = "HATCH_EGRESS_ENV"

	// EgressGate is the init container that holds back every other container
	// of a limited workspace until its NetworkPolicy holds.
	EgressGate = "egress-gate"
)

var (
	ErrEgressOff       = errors.New("this hatch has no egress proxy, so it can't limit what a workspace reaches; ask your administrator to set the chart's egress.enabled")
	ErrEgressBoth      = errors.New("egress takes allow or unlimited, not both")
	ErrEgressUnlimited = errors.New("the chart's egress.ceiling limits every workspace, so none can be unlimited")
	ErrEgressAddresses = errors.New("egress is enabled but the Services hatch-gateway and hatch-egress have no cluster addresses in HATCH_GATEWAY_SERVICE_HOST and HATCH_EGRESS_SERVICE_HOST, which Kubernetes sets in every pod started after them")
)

// Egress is how workspaces under egress control reach the proxy, and the
// limits the chart sets.
type Egress struct {
	Enabled bool `json:"enabled"`
	// Default is the allow list of a workspace created without one.
	Default []string `json:"default"`
	// Ceiling covers every domain a list may hold; empty covers all.
	Ceiling []string `json:"ceiling"`
	// Port is the proxy Service's.
	Port uint16 `json:"port"`

	gateway, proxy netip.Addr
}

// WithEgressAddresses sets the cluster addresses of the gateway's and the
// proxy's Service, which limited workspaces need because they have no DNS. It
// reads none while egress control is off.
func (c Config) WithEgressAddresses(gateway, proxy string) (Config, error) {
	if !c.Egress.Enabled {
		return c, nil
	}
	g, errG := netip.ParseAddr(gateway)
	p, errP := netip.ParseAddr(proxy)
	if errG != nil || errP != nil {
		return Config{}, ErrEgressAddresses
	}
	c.Egress.gateway, c.Egress.proxy = g, p
	return c, nil
}

func (e *Egress) validate() error {
	if !e.Enabled {
		return nil
	}
	if e.Port == 0 {
		return errors.New("egress needs the proxy Service's port")
	}
	var err error
	e.Default, e.Ceiling, err = egress.ParseLimits(e.Default, e.Ceiling)
	return err
}

// EgressPolicy is a parsed egress setting.
type EgressPolicy struct {
	Limited bool
	Allow   []string
}

func (e Egress) parse(in *hatchv1alpha1.Egress) (*EgressPolicy, error) {
	switch {
	case in == nil:
		return nil, nil
	case !e.Enabled && !in.Unlimited:
		return nil, ErrEgressOff
	case in.Unlimited && len(in.Allow) > 0:
		return nil, ErrEgressBoth
	case in.Unlimited && len(e.Ceiling) > 0:
		return nil, ErrEgressUnlimited
	case in.Unlimited:
		return &EgressPolicy{}, nil
	}
	allow, err := egress.ParseDomains(in.Allow)
	if err != nil {
		return nil, fmt.Errorf("egress: %w", err)
	}
	if err := egress.Within(e.Ceiling, allow); err != nil {
		return nil, fmt.Errorf("egress: %w", err)
	}
	return &EgressPolicy{Limited: true, Allow: allow}, nil
}

func (e Egress) parseNew(in *hatchv1alpha1.Egress) (*EgressPolicy, error) {
	if in == nil && e.Enabled && len(e.Default) > 0 {
		return &EgressPolicy{Limited: true, Allow: e.Default}, nil
	}
	return e.parse(in)
}

// EgressOf reads sb's allow list, and whether it has one.
func EgressOf(sb *agentsv1beta1.Sandbox) (allow []string, limited bool) {
	value, limited := sb.Annotations[EgressAnnotation]
	if value == "" {
		return []string{}, limited
	}
	return strings.Split(value, ","), limited
}

// EgressLimits reports whether sb may reach only listed domains.
func (c Config) EgressLimits(sb *agentsv1beta1.Sandbox) bool {
	_, limited := EgressOf(sb)
	return c.Egress.Enabled && (limited || len(c.Egress.Ceiling) > 0)
}

func egressView(sb *agentsv1beta1.Sandbox) *hatchv1alpha1.Egress {
	allow, limited := EgressOf(sb)
	if !limited {
		return nil
	}
	return &hatchv1alpha1.Egress{Allow: allow}
}

// EgressRewired reports whether next's pod reaches the network another way
// than prev's, which takes a restart. A new allow list alone doesn't: the
// proxy reads it from the Sandbox.
func EgressRewired(prev, next *agentsv1beta1.Sandbox) bool {
	return proxyOf(prev) != proxyOf(next) || !equality.Semantic.DeepEqual(prev.Spec.PodTemplate.Spec.HostAliases, next.Spec.PodTemplate.Spec.HostAliases)
}

func proxyOf(sb *agentsv1beta1.Sandbox) string {
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		for _, e := range ct.Env {
			if ct.Name == Container && e.Name == proxyVars[0] {
				return e.Value
			}
		}
	}
	return ""
}

func (c Config) withEgress(sb *agentsv1beta1.Sandbox, p *EgressPolicy) {
	if p == nil {
		return
	}
	c.withoutEgress(sb)
	if !p.Limited {
		return
	}
	annotate(sb, EgressAnnotation, strings.Join(p.Allow, ","))
	if sb.Spec.PodTemplate.ObjectMeta.Labels == nil {
		sb.Spec.PodTemplate.ObjectMeta.Labels = map[string]string{}
	}
	sb.Spec.PodTemplate.ObjectMeta.Labels[EgressLabel] = EgressLimited
	pod := &sb.Spec.PodTemplate.Spec
	pod.HostAliases = append(pod.HostAliases, corev1.HostAlias{IP: c.Egress.gateway.String(), Hostnames: []string{c.WorkspaceGateway.Host}})
	pod.DNSPolicy, pod.DNSConfig = corev1.DNSNone, &corev1.PodDNSConfig{Nameservers: []string{"127.0.0.1"}}
	pod.Volumes = append(pod.Volumes, corev1.Volume{Name: egressVolume, VolumeSource: corev1.VolumeSource{
		ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: egressConfigMap}},
	}})
	for i := range pod.Containers {
		ct := &pod.Containers[i]
		ct.Env = append(ct.Env, c.proxyEnv()...)
		if ct.Name == Container {
			ct.Env = append(ct.Env, trustEnv(ct)...)
			ct.VolumeMounts = append(ct.VolumeMounts, corev1.VolumeMount{Name: egressVolume, MountPath: egressDir, ReadOnly: true})
		}
	}
}

const gateScript = `set -eu
if ! command -v bash >/dev/null || ! command -v timeout >/dev/null; then
  echo "hatch: this image lacks bash or timeout, so hatch can't check that the egress NetworkPolicy holds" >&2
  exit 1
fi
tries=0
while timeout 2 bash -c '</dev/tcp/$KUBERNETES_SERVICE_HOST/$KUBERNETES_SERVICE_PORT' 2>/dev/null; do
  echo "hatch: waiting for the cluster to apply this workspace's egress NetworkPolicy"
  tries=$((tries + 1))
  if [ "$tries" -ge 60 ]; then
    echo "hatch: the cluster doesn't enforce this workspace's egress NetworkPolicy: the Kubernetes API still answers" >&2
    exit 1
  fi
  sleep 1
done
`

func withEgressGate(sb *agentsv1beta1.Sandbox) {
	pod := &sb.Spec.PodTemplate.Spec
	pod.InitContainers = slices.DeleteFunc(pod.InitContainers, func(ct corev1.Container) bool { return ct.Name == EgressGate })
	if _, limited := EgressOf(sb); !limited {
		return
	}
	i := slices.IndexFunc(pod.Containers, func(ct corev1.Container) bool { return ct.Name == Container })
	if i < 0 {
		return
	}
	ws := pod.Containers[i]
	limits := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("64Mi")}
	pod.InitContainers = append([]corev1.Container{{
		Name:            EgressGate,
		Image:           ws.Image,
		ImagePullPolicy: ws.ImagePullPolicy,
		Command:         []string{"sh", "-c", gateScript},
		Resources:       corev1.ResourceRequirements{Requests: limits, Limits: limits},
		SecurityContext: ws.SecurityContext.DeepCopy(),
	}}, pod.InitContainers...)
}

func (c Config) withoutEgress(sb *agentsv1beta1.Sandbox) {
	delete(sb.Annotations, EgressAnnotation)
	delete(sb.Spec.PodTemplate.ObjectMeta.Labels, EgressLabel)
	pod, template := &sb.Spec.PodTemplate.Spec, c.Template.Spec.PodTemplate.Spec
	pod.HostAliases, pod.DNSPolicy, pod.DNSConfig = slices.Clone(template.HostAliases), template.DNSPolicy, template.DNSConfig.DeepCopy()
	pod.Volumes = slices.DeleteFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Name == egressVolume })
	for i := range pod.Containers {
		ct := &pod.Containers[i]
		ct.VolumeMounts = slices.DeleteFunc(ct.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == egressVolume })
		ct.Env = slices.DeleteFunc(ct.Env, func(e corev1.EnvVar) bool { return slices.Contains(egressEnv, e.Name) })
	}
}

var (
	proxyVars  = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"}
	bypass     = []string{"NO_PROXY", "no_proxy"}
	bundles    = []string{"SSL_CERT_FILE", "CURL_CA_BUNDLE", "GIT_SSL_CAINFO", "REQUESTS_CA_BUNDLE", "AWS_CA_BUNDLE", "NODE_EXTRA_CA_CERTS"}
	nodeProxy  = "NODE_USE_ENV_PROXY"
	sessionEnv = slices.Concat(proxyVars, bypass, []string{nodeProxy}, bundles)
	egressEnv  = append(slices.Clone(sessionEnv), egressEnvList)
)

func (c Config) proxyEnv() []corev1.EnvVar {
	env := []corev1.EnvVar{{Name: nodeProxy, Value: "1"}}
	for _, name := range proxyVars {
		env = append(env, corev1.EnvVar{Name: name, Value: "http://" + netip.AddrPortFrom(c.Egress.proxy, c.Egress.Port).String()})
	}
	for _, name := range bypass {
		env = append(env, corev1.EnvVar{Name: name, Value: "localhost,127.0.0.1,::1," + c.WorkspaceGateway.Host})
	}
	return env
}

func trustEnv(ct *corev1.Container) []corev1.EnvVar {
	home := "/home/hatch"
	for _, m := range ct.VolumeMounts {
		if m.Name == HomeVolume {
			home = m.MountPath
		}
	}
	env := []corev1.EnvVar{{Name: egressEnvList, Value: strings.Join(sessionEnv, " ")}}
	for _, name := range bundles {
		env = append(env, corev1.EnvVar{Name: name, Value: home + "/" + egressBundle})
	}
	return env
}
