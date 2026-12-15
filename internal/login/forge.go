package login

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A Forge is a git host whose CLI a User links once, for every workspace:
// `hatch-forge login <name> <host> <scopes>` signs its CLI in to host, and
// `hatch-forge logout <name> <host>` signs it out. Dir is the CLI's config
// directory under the home directory, which holds the token and the git
// config the workspaces include. A forge with DeviceCode prints a one-time
// code for its owner to enter on the forge; one without asks for a token the
// owner makes at TokenPage on the forge, with Scopes. Scopes are what the
// token may do, in the forge's own names.
type Forge struct {
	Name        string
	Label       string
	CLI         string
	DefaultHost string
	Dir         string
	Scopes      []string
	DeviceCode  bool
	TokenPage   string
}

// Forges are the forges a User can link, in the order the Account page shows them.
var Forges = []Forge{
	{Name: "github", Label: "GitHub", CLI: "gh", DefaultHost: "github.com", Dir: ".config/gh", Scopes: []string{"repo", "read:org", "gist", "workflow"}, DeviceCode: true},
	{Name: "gitlab", Label: "GitLab", CLI: "glab", DefaultHost: "gitlab.com", Dir: ".config/glab-cli", Scopes: []string{"api", "write_repository"}, TokenPage: "/-/user_settings/personal_access_tokens"},
}

// ForgeNamed finds a forge by name.
func ForgeNamed(name string) (Forge, bool) {
	i := slices.IndexFunc(Forges, func(f Forge) bool { return f.Name == name })
	if i < 0 {
		return Forge{}, false
	}
	return Forges[i], true
}

// LoginCommand links the forge at host.
func (f Forge) LoginCommand(host string) []string {
	return []string{"hatch-forge", "login", f.Name, host, strings.Join(f.Scopes, ",")}
}

// LogoutCommand unlinks the forge at host.
func (f Forge) LogoutCommand(host string) []string {
	return []string{"hatch-forge", "logout", f.Name, host}
}

var (
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+(:[0-9]{1,5})?$`)
	accountPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,254}$`)
	// LinkedAccount is the last line hatch-forge prints when it linked a forge.
	LinkedAccount = regexp.MustCompile(`^Linked as @([A-Za-z0-9][A-Za-z0-9._-]{0,254}) on \S+\.$`)

	ErrHost = errors.New("the host must be a hostname such as github.com or gitlab.example.com, with an optional :port and no scheme or path")
)

// ParseHost reads the host a forge is linked at, or the forge's default host
// when it is empty.
func (f Forge) ParseHost(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return f.DefaultHost, nil
	}
	if !ValidHost(s) {
		return "", fmt.Errorf("%q: %w", s, ErrHost)
	}
	return s, nil
}

// ValidAccount reports whether s is a username a forge could have.
func ValidAccount(s string) bool {
	return accountPattern.MatchString(s)
}

// ValidHost reports whether s is a host ParseHost accepts.
func ValidHost(s string) bool {
	return len(s) <= 253 && hostPattern.MatchString(s)
}
