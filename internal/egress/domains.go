// Package egress holds the rules of hatch's outbound proxy: which domains a
// workspace may reach, which addresses the proxy may dial, and which requests
// get a credential the workspace never sees.
package egress

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

const MaxDomains = 200

var (
	ErrDomain         = errors.New("a domain is a host such as api.example.com, or *.example.com for every host under example.com: lowercase ASCII with at least two labels, no scheme, port, path or IP address")
	ErrTooManyDomains = fmt.Errorf("an allow list holds at most %d domains", MaxDomains)

	hostname = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ParseHost checks the name of one host and returns it in lower case without
// a trailing dot. IP addresses are refused: no domain in a list covers one.
func ParseHost(s string) (string, error) {
	host := strings.ToLower(strings.TrimSuffix(s, "."))
	if _, err := netip.ParseAddr(host); err == nil || len(host) > 253 || !hostname.MatchString(host) || allDigits(host[strings.LastIndex(host, ".")+1:]) {
		return "", fmt.Errorf("%.100q: %w", s, ErrDomain)
	}
	return host, nil
}

func allDigits(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}

// ParseDomains checks an allow list and returns it sorted, in lower case and
// without duplicates.
func ParseDomains(list []string) ([]string, error) {
	if len(list) > MaxDomains {
		return nil, ErrTooManyDomains
	}
	domains := make([]string, 0, len(list))
	for _, s := range list {
		name, wildcard := strings.CutPrefix(s, "*.")
		host, err := ParseHost(name)
		if err != nil {
			return nil, fmt.Errorf("%.100q: %w", s, ErrDomain)
		}
		if wildcard {
			host = "*." + host
		}
		domains = append(domains, host)
	}
	slices.Sort(domains)
	return slices.Compact(domains), nil
}

// Covers reports whether allow holds domain, which is a host or itself a
// wildcard. *.example.com covers api.example.com, a.b.example.com and
// *.api.example.com, and not example.com.
func Covers(allow []string, domain string) bool {
	return slices.ContainsFunc(allow, func(a string) bool {
		under, wildcard := strings.CutPrefix(a, "*")
		return a == domain || wildcard && strings.HasSuffix(domain, under)
	})
}
