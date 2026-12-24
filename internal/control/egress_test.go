package control_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/egress"
)

func egressConfig(t *testing.T, limits string) control.Config {
	t.Helper()
	c, err := control.ParseConfig([]byte(settings+"\negress: {enabled: true, port: 3128"+limits+"}\n"), chartTemplate(t), chartBuild(t))
	if err != nil {
		t.Fatal(err)
	}
	if c, err = c.WithEgressAddresses("10.96.0.10", "10.96.0.11"); err != nil {
		t.Fatal(err)
	}
	return c
}

func allow(domains ...string) *hatchv1alpha1.Egress {
	return &hatchv1alpha1.Egress{Allow: domains}
}

func withEgress(e *hatchv1alpha1.Egress) control.CreateInput {
	return control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Docker: true, Egress: e}}
}

func TestALimitedWorkspaceReachesOnlyTheProxyAndTheGateway(t *testing.T) {
	c := egressConfig(t, "")
	sb := create(t, c, withEgress(allow("PyPI.org", "*.example.com")))
	if got, limited := control.EgressOf(sb); !limited || !slices.Equal(got, []string{"*.example.com", "pypi.org"}) {
		t.Fatalf("EgressOf = %v, %v", got, limited)
	}
	pod := sb.Spec.PodTemplate
	if pod.ObjectMeta.Labels[control.EgressLabel] != control.EgressLimited {
		t.Error("the pod lacks the label the NetworkPolicy selects")
	}
	if pod.Spec.DNSPolicy != corev1.DNSNone || len(pod.Spec.HostAliases) != 1 || pod.Spec.HostAliases[0].IP != "10.96.0.10" {
		t.Errorf("dnsPolicy %s, hostAliases %v; want no DNS and the gateway by address", pod.Spec.DNSPolicy, pod.Spec.HostAliases)
	}
	for _, ct := range pod.Spec.Containers {
		if got := env(ct, "HTTPS_PROXY"); got != "http://10.96.0.11:3128" {
			t.Errorf("container %s has HTTPS_PROXY %q", ct.Name, got)
		}
	}
	ws := workspaceContainer(t, sb)
	for _, name := range strings.Fields(env(ws, "HATCH_EGRESS_ENV")) {
		if value := env(ws, name); value == "" || strings.ContainsAny(value, " \"") {
			t.Errorf("%s = %q, want a value sshd's SetEnv takes", name, value)
		}
	}
	if got := c.View(sb).Egress; got == nil || len(got.Allow) != 2 {
		t.Errorf("the view shows egress %v", got)
	}
}

func TestEgressSettings(t *testing.T) {
	off, open := newConfig(t), egressConfig(t, "")
	byDefault, capped := egressConfig(t, ", default: [pypi.org]"), egressConfig(t, `, ceiling: ["*.example.com"]`)
	unlimited := &hatchv1alpha1.Egress{Unlimited: true}
	tests := []struct {
		name    string
		config  control.Config
		in      *hatchv1alpha1.Egress
		want    []string
		limited bool
		err     error
	}{
		{"off, unset", off, nil, nil, false, nil},
		{"off, a list", off, allow("pypi.org"), nil, false, control.ErrEgressOff},
		{"unset without a default", open, nil, nil, false, nil},
		{"an empty list reaches nothing", open, allow(), []string{}, true, nil},
		{"a bad domain", open, allow("https://pypi.org"), nil, false, egress.ErrDomain},
		{"a list and unlimited", open, &hatchv1alpha1.Egress{Allow: []string{"pypi.org"}, Unlimited: true}, nil, false, control.ErrEgressBoth},
		{"the default", byDefault, nil, []string{"pypi.org"}, true, nil},
		{"unlimited past the default", byDefault, unlimited, nil, false, nil},
		{"the ceiling as default", capped, nil, []string{"*.example.com"}, true, nil},
		{"inside the ceiling", capped, allow("api.example.com"), []string{"api.example.com"}, true, nil},
		{"past the ceiling", capped, allow("pypi.org"), nil, false, egress.ErrCeiling},
		{"a wider wildcard than the ceiling's", capped, allow("*.com.example.org"), nil, false, egress.ErrCeiling},
		{"unlimited under a ceiling", capped, unlimited, nil, false, control.ErrEgressUnlimited},
	}
	for _, tt := range tests {
		parsed, err := tt.config.ParseCreate("ada", withEgress(tt.in))
		if !errors.Is(err, tt.err) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.err)
		}
		if err != nil {
			continue
		}
		got, limited := control.EgressOf(tt.config.Render("ada", parsed, now))
		if limited != tt.limited || limited && !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, limited %v; want %v, %v", tt.name, got, limited, tt.want, tt.limited)
		}
	}
}

func TestOnlyTurningTheLimitOnOrOffRestarts(t *testing.T) {
	c := egressConfig(t, "")
	plain := create(t, c, withEgress(nil))
	update := func(e *hatchv1alpha1.Egress) control.Update {
		u, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Egress: e})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	limited := c.Apply(plain, update(allow("pypi.org")), now)
	longer := c.Apply(limited, update(allow("pypi.org", "example.com")), now)
	kept := c.Apply(longer, update(nil), now)
	back := c.Apply(kept, update(&hatchv1alpha1.Egress{Unlimited: true}), now)
	if !control.EgressRewired(plain, limited) || control.EgressRewired(limited, longer) || !control.EgressRewired(longer, back) {
		t.Error("want a restart only when the limit is turned on or off")
	}
	if got, limited := control.EgressOf(kept); !limited || len(got) != 2 {
		t.Errorf("an update without egress left %v, %v", got, limited)
	}
	if !equality.Semantic.DeepEqual(plain.Spec, back.Spec) {
		t.Error("lifting the limit left some of its wiring behind")
	}
}

func TestTheGateRunsBeforeEveryOtherContainer(t *testing.T) {
	c := withLogins(egressConfig(t, ""))
	sb := create(t, c, withEgress(allow("pypi.org")))
	repinned, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Image: "docker.io/library/debian:13"})
	if err != nil {
		t.Fatal(err)
	}
	for name, sb := range map[string]*agentsv1beta1.Sandbox{"created": sb, "updated": c.Apply(sb, repinned, now)} {
		pod := sb.Spec.PodTemplate.Spec
		if !slices.ContainsFunc(pod.Containers, func(ct corev1.Container) bool { return ct.Name == "docker" }) {
			t.Fatalf("%s: the workspace has no docker container", name)
		}
		var order []string
		for _, ct := range pod.InitContainers {
			order = append(order, ct.Name)
		}
		if !slices.Equal(order, []string{control.EgressGate, control.LoginContainer}) {
			t.Errorf("%s: init containers %v, want the gate first", name, order)
			continue
		}
		if got, want := pod.InitContainers[0].Image, workspaceContainer(t, sb).Image; got != want {
			t.Errorf("%s: the gate runs %s, want the workspace's own image %s", name, got, want)
		}
	}
}

func TestEgressNeedsTheServicesAddresses(t *testing.T) {
	c := egressConfig(t, "")
	if _, err := c.WithEgressAddresses("10.96.0.10", ""); !errors.Is(err, control.ErrEgressAddresses) {
		t.Errorf("no proxy address: %v", err)
	}
	if _, err := newConfig(t).WithEgressAddresses("", ""); err != nil {
		t.Errorf("egress off: %v", err)
	}
}
