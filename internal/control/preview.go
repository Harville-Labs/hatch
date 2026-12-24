package control

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const maxHostLabel = 63

var ErrPreviewHost = errors.New("a preview's host is <port>-<workspace>.<preview domain>")

// Previews is where the web app serves the ports of workspaces: each at
// <port>-<workspace>.Domain. An empty Domain turns previews off.
type Previews struct {
	Domain string `json:"domain"`
}

// Preview is one port of one workspace.
type Preview struct {
	Workspace workspace.Name
	Port      int
}

// Serves reports whether host, without a port, is one of the domain's.
func (p Previews) Serves(host string) bool {
	return p.Domain != "" && strings.HasSuffix(strings.ToLower(host), "."+p.Domain)
}

func (p Previews) Parse(host string) (Preview, error) {
	label, ok := strings.CutSuffix(strings.ToLower(host), "."+p.Domain)
	port, name, dash := strings.Cut(label, "-")
	number, err := strconv.ParseUint(port, 10, 16)
	if p.Domain == "" || !ok || !dash || err != nil || number == 0 || port[0] == '0' {
		return Preview{}, fmt.Errorf("%q: %w", host, ErrPreviewHost)
	}
	ws, err := workspace.ParseName(name)
	if err != nil {
		return Preview{}, fmt.Errorf("%q: %w", host, ErrPreviewHost)
	}
	return Preview{Workspace: ws, Port: int(number)}, nil
}

// URL is the pattern of name's preview URLs, with PORT for the port, or empty
// when previews are off or name is too long for one.
func (p Previews) URL(name string) string {
	if p.Domain == "" || len("65535-")+len(name) > maxHostLabel {
		return ""
	}
	return "https://PORT-" + name + "." + p.Domain
}
