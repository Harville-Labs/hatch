package egress_test

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/egress"
)

func TestParseDomainsAcceptsOnlyHostsAndWildcards(t *testing.T) {
	got, err := egress.ParseDomains([]string{"API.Example.com", "*.pypi.org", "api.example.com."})
	if err != nil || !slices.Equal(got, []string{"*.pypi.org", "api.example.com"}) {
		t.Fatalf("ParseDomains = %v, %v; want both domains once, in lower case", got, err)
	}
	for _, bad := range []string{"", "*", "*.com", "com", "https://example.com", "example.com:443", "example.com/x", "a.*.example.com", "*example.com", "10.0.0.1", "[::1]", "0x7f.1", "exa mple.com", "example.com,evil.com", "-a.example.com", "bücher.example"} {
		if got, err := egress.ParseDomains([]string{bad}); !errors.Is(err, egress.ErrDomain) {
			t.Errorf("ParseDomains(%q) = %v, %v; want ErrDomain", bad, got, err)
		}
	}
	if _, err := egress.ParseDomains(make([]string, egress.MaxDomains+1)); !errors.Is(err, egress.ErrTooManyDomains) {
		t.Errorf("a list past the limit: %v", err)
	}
}

func TestAWildcardCoversOnlyHostsUnderItsDomain(t *testing.T) {
	allow := []string{"*.example.com", "exact.org"}
	for host, want := range map[string]bool{
		"api.example.com": true, "a.b.example.com": true, "*.api.example.com": true, "exact.org": true,
		"example.com": false, "badexample.com": false, "api.example.com.evil.net": false, "sub.exact.org": false, "*.exact.org": false,
	} {
		if egress.Covers(allow, host) != want {
			t.Errorf("Covers(%q) = %v, want %v", host, !want, want)
		}
	}
}

func rules(t *testing.T, settings string) egress.Rules {
	t.Helper()
	r, err := egress.ParseRules([]byte(settings))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAuthorizeHoldsTheListTheCeilingAndThePorts(t *testing.T) {
	open := rules(t, `{ports: [80, 443], internalHosts: ["git.internal.example:8443"]}`)
	capped := rules(t, `{ports: [443], ceiling: ["*.example.com"], default: [api.example.com]}`)
	limited := func(allow ...string) egress.Workspace {
		return egress.Workspace{Name: "dev", Limited: true, Allow: allow}
	}
	tests := []struct {
		name   string
		rules  egress.Rules
		from   egress.Workspace
		target egress.Target
		want   error
	}{
		{"a listed host", open, limited("api.example.com"), egress.Target{Host: "api.example.com", Port: 443}, nil},
		{"an unlisted host", open, limited("api.example.com"), egress.Target{Host: "evil.net", Port: 443}, egress.ErrNotAllowed},
		{"an empty list", open, limited(), egress.Target{Host: "api.example.com", Port: 443}, egress.ErrNotAllowed},
		{"a workspace with no list", open, egress.Workspace{Name: "dev"}, egress.Target{Host: "api.example.com", Port: 443}, egress.ErrNotLimited},
		{"another port", open, limited("api.example.com"), egress.Target{Host: "api.example.com", Port: 22}, egress.ErrPort},
		{"an internal host's port", open, limited("git.internal.example"), egress.Target{Host: "git.internal.example", Port: 8443}, nil},
		{"a list older than the ceiling", capped, limited("evil.net"), egress.Target{Host: "evil.net", Port: 443}, egress.ErrCeiling},
		{"no list under a ceiling gets the default", capped, egress.Workspace{Name: "dev"}, egress.Target{Host: "api.example.com", Port: 443}, nil},
		{"no list under a ceiling, past the default", capped, egress.Workspace{Name: "dev"}, egress.Target{Host: "www.example.com", Port: 443}, egress.ErrNotAllowed},
	}
	for _, tt := range tests {
		if err := tt.rules.Authorize(tt.from, tt.target); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestOnlyPublicAddressesAreDialable(t *testing.T) {
	r := rules(t, `{ports: [443], deniedCIDRs: [8.8.8.0/24], internalHosts: ["vllm.models.svc.cluster.local:8000"]}`)
	public := egress.Target{Host: "api.example.com", Port: 443}
	internal := egress.Target{Host: "vllm.models.svc.cluster.local", Port: 8000}
	for _, addr := range []string{"1.1.1.1", "2606:4700::1111", "::ffff:1.1.1.1"} {
		if err := r.Dialable(public, netip.MustParseAddr(addr)); err != nil {
			t.Errorf("%s: %v, want it allowed", addr, err)
		}
	}
	for _, addr := range []string{
		"10.0.0.1", "172.16.0.1", "192.168.1.1", "127.0.0.1", "169.254.169.254", "0.0.0.0", "100.64.0.1", "224.0.0.1", "255.255.255.255", "168.63.129.16", "8.8.8.8",
		"::1", "::", "fe80::1", "fd00:ec2::254", "ff02::1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "64:ff9b::a00:1", "2002:a00:1::1",
	} {
		if err := r.Dialable(public, netip.MustParseAddr(addr)); !errors.Is(err, egress.ErrAddress) {
			t.Errorf("%s: %v, want ErrAddress", addr, err)
		}
	}
	if err := r.Dialable(internal, netip.MustParseAddr("10.96.0.10")); err != nil {
		t.Errorf("an internal host at a cluster address: %v", err)
	}
	if err := r.Dialable(egress.Target{Host: internal.Host, Port: 443}, netip.MustParseAddr("10.96.0.10")); !errors.Is(err, egress.ErrAddress) {
		t.Errorf("an internal host on another port: %v, want ErrAddress", err)
	}
	for _, addr := range []string{"127.0.0.1", "::1", "169.254.169.254"} {
		if err := r.Dialable(internal, netip.MustParseAddr(addr)); !errors.Is(err, egress.ErrAddress) {
			t.Errorf("an internal host at %s: %v, want ErrAddress", addr, err)
		}
	}
}

func TestParseRulesNamesTheSettingThatIsWrong(t *testing.T) {
	for settings, want := range map[string]string{
		`{ports: []}`: "egress.ports",
		`{ports: [443], default: [evil.net], ceiling: ["*.example.com"]}`: "egress.default",
		`{ports: [443], ceiling: ["*"]}`:                                  "egress.ceiling",
		`{ports: [443], internalHosts: [vllm.models]}`:                    "egress.internalHosts",
		`{ports: [443], deniedCIDRs: [10.0.0.0]}`:                         "isolation.deniedCIDRs",
		`{ports: [443], allowed: []}`:                                     "unknown field",
	} {
		if _, err := egress.ParseRules([]byte(settings)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseRules(%s) = %v, want an error naming %s", settings, err, want)
		}
	}
}

func TestABadSecretIsRefusedWithoutShowingIt(t *testing.T) {
	good := `{host: api.example.com, header: Authorization, value: Bearer hunter2, users: [ada]}`
	if s, err := egress.ParseSecret([]byte(good)); err != nil || s.Value != "Bearer hunter2" {
		t.Fatalf("ParseSecret = %+v, %v", s, err)
	}
	for _, change := range [][2]string{
		{"api.example.com", `"*.example.com"`}, {"api.example.com", `"api.example.com:443"`}, {"Authorization", "Host"}, {"Authorization", `"X Key"`},
		{"Bearer hunter2", `"hunter2\r\nX: y"`}, {"Bearer hunter2", `"hunter2\n"`}, {"[ada]", "[]"}, {"[ada]", "[Ada]"}, {"users:", "user:"}, {good, "hunter2"}, {"value: Bearer", "value Bearer"},
	} {
		_, err := egress.ParseSecret([]byte(strings.Replace(good, change[0], change[1], 1)))
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s for %s: %v, want an error without the value", change[1], change[0], err)
		}
	}
}

func TestSecretsReachOnlyTheirUsersWorkspacesAndHost(t *testing.T) {
	all := []egress.Secret{
		{Host: "api.example.com", Port: 443, Header: "Authorization", Value: "a", Users: []string{"ada"}},
		{Host: "api.example.com", Port: 443, Header: "X-Key", Value: "b", Users: []string{"ada"}, Workspaces: []string{"prod"}},
		{Host: "api.example.com", Port: 443, Header: "X_KEY", Value: "c", Users: []string{"ada"}, Workspaces: []string{"clash", "prod2"}},
		{Host: "api.example.com", Port: 443, Header: "x-key", Value: "d", Users: []string{"ada"}, Workspaces: []string{"clash"}},
	}
	count := func(name, owner, host string, port uint16) int {
		got, err := egress.SecretsFor(all, egress.Workspace{Name: name, Owner: owner}, egress.Target{Host: host, Port: port})
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if n := count("dev", "ada", "api.example.com", 443); n != 1 {
		t.Errorf("dev of ada gets %d secrets, want 1", n)
	}
	if n := count("prod", "ada", "api.example.com", 443); n != 2 {
		t.Errorf("prod of ada gets %d secrets, want 2", n)
	}
	for _, n := range []int{count("dev", "bob", "api.example.com", 443), count("dev", "", "api.example.com", 443), count("dev", "ada", "www.example.com", 443), count("dev", "ada", "api.example.com", 80)} {
		if n != 0 {
			t.Errorf("another user, host or port gets %d secrets, want none", n)
		}
	}
	if _, err := egress.SecretsFor(all, egress.Workspace{Name: "clash", Owner: "ada"}, egress.Target{Host: "api.example.com", Port: 443}); !errors.Is(err, egress.ErrSecretClash) {
		t.Errorf("two entries for one header: %v, want ErrSecretClash", err)
	}
}
