package egress

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrSecretClash = errors.New("two entries of Secret hatch-egress-secrets set the same header for this workspace and host; remove one")

// Secret is one entry of Secret hatch-egress-secrets: a header the proxy sets
// on its users' HTTPS requests to one host.
type Secret struct {
	Host string `json:"host"`
	// Port is where the host serves HTTPS; 0 means 443.
	Port   uint16 `json:"port,omitempty"`
	Header string `json:"header"`
	Value  string `json:"value"`
	// Users own the workspaces that may use it.
	Users []string `json:"users"`
	// Workspaces narrows it to those of the users' workspaces; empty means all.
	Workspaces []string `json:"workspaces,omitempty"`
}

var (
	headerName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	headerValue = regexp.MustCompile(`^[!-~]([ -~]*[!-~])?$`)
	framing     = []string{"connection", "content-length", "host", "keep-alive", "proxy-authorization", "proxy-connection", "te", "trailer", "transfer-encoding", "upgrade"}
)

// ParseSecret checks one entry. Its errors never hold the entry's text, which
// the proxy would log.
func ParseSecret(data []byte) (Secret, error) {
	var s Secret
	if yaml.UnmarshalStrict(data, &s) != nil {
		return Secret{}, errors.New("it isn't a YAML object with only host, port, header, value, users and workspaces")
	}
	host, err := ParseHost(s.Host)
	if err != nil {
		return Secret{}, errors.New("host must be one host such as api.example.com, without a wildcard, scheme or port")
	}
	s.Host = host
	if s.Port == 0 {
		s.Port = 443
	}
	if !headerName.MatchString(s.Header) || slices.Contains(framing, strings.ToLower(s.Header)) {
		return Secret{}, errors.New("header must be the name of a request header such as Authorization or X-Api-Key")
	}
	if !headerValue.MatchString(s.Value) {
		return Secret{}, errors.New("value must be the header's whole value on one line of ASCII, such as Bearer <key>, with no space around it")
	}
	if len(s.Users) == 0 {
		return Secret{}, errors.New("users must name at least one User whose workspaces may use it")
	}
	for _, name := range slices.Concat(s.Users, s.Workspaces) {
		if _, err := workspace.ParseName(name); err != nil {
			return Secret{}, errors.New("users and workspaces must hold the names of Users and workspaces")
		}
	}
	return s, nil
}

// SecretsFor picks the secrets w's requests to t get, and refuses two that
// set one header.
func SecretsFor(all []Secret, w Workspace, t Target) ([]Secret, error) {
	var picked []Secret
	for _, s := range all {
		if t != (Target{s.Host, s.Port}) || !slices.Contains(s.Users, w.Owner) || len(s.Workspaces) > 0 && !slices.Contains(s.Workspaces, w.Name) {
			continue
		}
		if slices.ContainsFunc(picked, func(p Secret) bool { return SameHeader(p.Header, s.Header) }) {
			return nil, fmt.Errorf("%s: %w", s.Header, ErrSecretClash)
		}
		picked = append(picked, s)
	}
	return picked, nil
}

// SameHeader reports whether a server could read header names a and b as one:
// CGI-style servers turn - into _.
func SameHeader(a, b string) bool {
	return strings.EqualFold(strings.ReplaceAll(a, "_", "-"), strings.ReplaceAll(b, "_", "-"))
}
