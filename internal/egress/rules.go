package egress

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

var (
	ErrNotLimited = errors.New("this workspace isn't under egress control, so it doesn't go through the proxy")
	ErrNotAllowed = errors.New("the domain isn't on this workspace's egress allow list")
	ErrCeiling    = errors.New("the domain is outside the chart's egress.ceiling")
	ErrPort       = errors.New("the port isn't in the chart's egress.ports")
	ErrAddress    = errors.New("the name resolves to a private, local or cluster address, which only hosts in the chart's egress.internalHosts may")
)

// Workspace is who a connection to the proxy comes from.
type Workspace struct {
	Name  string
	Owner string
	// Limited is whether it has an allow list. Without one, only a chart with
	// egress.ceiling lets it through the proxy.
	Limited bool
	Allow   []string
}

// Target is a host and port a workspace asks for.
type Target struct {
	Host string
	Port uint16
}

func (t Target) String() string {
	return t.Host + ":" + strconv.Itoa(int(t.Port))
}

// ParseTarget reads host[:port] from a request, with fallback as the port
// when it names none.
func ParseTarget(authority string, fallback uint16) (Target, error) {
	name, port := authority, fallback
	if i := strings.LastIndexByte(authority, ':'); i >= 0 {
		n, err := strconv.ParseUint(authority[i+1:], 10, 16)
		if err != nil || n == 0 {
			return Target{}, fmt.Errorf("%.100q: the port must be a number from 1 to 65535", authority)
		}
		name, port = authority[:i], uint16(n)
	}
	host, err := ParseHost(name)
	return Target{Host: host, Port: port}, err
}

// Settings is the proxy's config file, rendered by the chart from its values.
type Settings struct {
	Default       []string `json:"default"`
	Ceiling       []string `json:"ceiling"`
	Ports         []uint16 `json:"ports"`
	InternalHosts []string `json:"internalHosts"`
	DeniedCIDRs   []string `json:"deniedCIDRs"`
}

// Rules decide what the proxy does for a workspace.
type Rules struct {
	fallback []string
	ceiling  []string
	ports    []uint16
	internal []Target
	denied   []netip.Prefix
}

func ParseRules(settings []byte) (Rules, error) {
	var s Settings
	if err := yaml.UnmarshalStrict(settings, &s); err != nil {
		return Rules{}, fmt.Errorf("parse settings: %w", err)
	}
	fallback, ceiling, err := ParseLimits(s.Default, s.Ceiling)
	errs := []error{err}
	r := Rules{fallback: fallback, ceiling: ceiling, ports: s.Ports}
	if len(s.Ports) == 0 || slices.Contains(s.Ports, 0) {
		errs = append(errs, errors.New("egress.ports must list ports from 1 to 65535, such as 80 and 443"))
	}
	for _, h := range s.InternalHosts {
		t, err := ParseTarget(h, 0)
		if err != nil || t.Port == 0 {
			errs = append(errs, fmt.Errorf("egress.internalHosts: %q must be <host>:<port>, such as vllm.models.svc.cluster.local:8000", h))
			continue
		}
		r.internal = append(r.internal, t)
	}
	for _, c := range s.DeniedCIDRs {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			errs = append(errs, fmt.Errorf("isolation.deniedCIDRs: %w", err))
			continue
		}
		r.denied = append(r.denied, p)
	}
	return r, errors.Join(errs...)
}

// ParseLimits checks the chart's default allow list and its ceiling. With a
// ceiling and no default, the ceiling is the default.
func ParseLimits(fallback, ceiling []string) ([]string, []string, error) {
	c, err := ParseDomains(ceiling)
	if err != nil {
		return nil, nil, fmt.Errorf("egress.ceiling: %w", err)
	}
	f, err := ParseDomains(fallback)
	if err != nil {
		return nil, nil, fmt.Errorf("egress.default: %w", err)
	}
	if err := Within(c, f); err != nil {
		return nil, nil, fmt.Errorf("egress.default: %w", err)
	}
	if len(f) == 0 {
		f = c
	}
	return f, c, nil
}

// Within refuses domains the ceiling doesn't cover. An empty ceiling allows
// every domain.
func Within(ceiling, domains []string) error {
	if len(ceiling) == 0 {
		return nil
	}
	for _, d := range domains {
		if !Covers(ceiling, d) {
			return fmt.Errorf("%s: %w (%s)", d, ErrCeiling, strings.Join(ceiling, ", "))
		}
	}
	return nil
}

// Authorize refuses a target w may not reach. It checks the ceiling again, so
// one lowered after a workspace got its list holds that workspace too.
func (r Rules) Authorize(w Workspace, t Target) error {
	allow := w.Allow
	if !w.Limited {
		if len(r.ceiling) == 0 {
			return ErrNotLimited
		}
		allow = r.fallback
	}
	if !Covers(allow, t.Host) {
		return ErrNotAllowed
	}
	if len(r.ceiling) > 0 && !Covers(r.ceiling, t.Host) {
		return ErrCeiling
	}
	if !slices.Contains(r.ports, t.Port) && !slices.Contains(r.internal, t) {
		return ErrPort
	}
	return nil
}

var azureHostAgent = "168.63.129.16/32"

var special = prefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	azureHostAgent,
	"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fec0::/10",
)

func prefixes(cidrs ...string) []netip.Prefix {
	list := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		list[i] = netip.MustParsePrefix(c)
	}
	return list
}

// Dialable refuses an address the proxy must not connect to for t. The dialer
// calls it with the address it is about to connect to, after resolving, so a
// name that changes its answer gains nothing. A host in egress.internalHosts
// may be private, but never loopback, link-local or multicast: those are the
// proxy itself and the node's metadata service.
func (r Rules) Dialable(t Target, addr netip.Addr) error {
	addr = addr.Unmap()
	in := func(p netip.Prefix) bool { return p.Contains(addr) }
	switch {
	case !addr.IsGlobalUnicast():
		return ErrAddress
	case slices.Contains(r.internal, t):
		return nil
	case addr.IsPrivate(), slices.ContainsFunc(special, in), slices.ContainsFunc(r.denied, in):
		return ErrAddress
	}
	return nil
}
