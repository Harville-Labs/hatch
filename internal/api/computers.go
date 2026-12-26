package api

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrComputersFromWorkspace = errors.New("a session from inside a workspace can't connect or disconnect computers: that would let a process in one workspace give itself a key to the others. Call it from the computer you want to connect, or ask your administrator to set api.computersFromWorkspaces")
	ErrIdentityFile           = errors.New("identityFile must be the path of the private key on your computer, such as ~/.ssh/hatch_laptop: '~/' or '/' and then letters, digits, '.', '_', '-' or '/'")

	identityFile = regexp.MustCompile(`^(~/|/)[A-Za-z0-9._/-]{1,255}$`)
)

// Key is one of the caller's keys, with the computer it belongs to if
// connect_computer added it.
type Key struct {
	workspace.AuthorizedKey
	Computer    string     `json:"computer,omitempty" jsonschema:"the computer connect_computer added this key for"`
	Origin      string     `json:"origin,omitempty" jsonschema:"the MCP client that connected the computer"`
	ConnectedAt *time.Time `json:"connectedAt,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty" jsonschema:"when the gateway stops accepting the key; connect_computer again renews it"`
	Expired     bool       `json:"expired,omitempty"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty" jsonschema:"when the key last logged in through the gateway, recorded at most once an hour"`
}

type ConnectComputerInput struct {
	Computer     string `json:"computer" jsonschema:"a name for this computer, such as its hostname; connecting the same name again replaces its key"`
	PublicKey    string `json:"publicKey" jsonschema:"the public key you generated on this computer: the one line of its .pub file. Never send the private key"`
	IdentityFile string `json:"identityFile" jsonschema:"where the private key is on this computer, such as ~/.ssh/hatch_laptop; the ~/.ssh/config entries point IdentityFile at it"`
	ExpiresIn    string `json:"expiresIn,omitempty" jsonschema:"how long the key works, from 1h to 2160h; empty means 720h (30 days)"`
}

type DisconnectComputerInput struct {
	Computer string `json:"computer" jsonschema:"the computer's name, as connect_computer was given it"`
}

// Connected is what connect_computer answers: the key's computer and expiry,
// and what reaches each of the caller's workspaces from it: a ~/.ssh/config
// entry, and the entries its desktop apps read.
type Connected struct {
	Computer  string    `json:"computer"`
	ExpiresAt time.Time `json:"expiresAt"`
	SSHConfig string    `json:"sshConfig" jsonschema:"append to ~/.ssh/config on this computer, replacing any Host block of the same name; then ssh <workspace> works"`
	Hosts     []string  `json:"hosts" jsonschema:"the Host names sshConfig defines, one per workspace"`

	DesktopApps []control.DesktopApp `json:"desktopApps" jsonschema:"for each of these apps installed on this computer, the entries that show the workspaces in it as remote machines"`
}

type Disconnected struct {
	Computer string `json:"computer"`
}

func (s *Service) keyList(user *hatchv1alpha1.User) KeyList {
	now := s.Now()
	keys := sandbox.KeysOf(user)
	computers := map[string]workspace.Computer{}
	for _, c := range keys.Computers {
		computers[c.Fingerprint] = c
	}
	out := KeyList{Keys: []Key{}}
	for _, k := range workspace.DescribeKeys(keys.Lines) {
		v := Key{AuthorizedKey: k}
		if used, ok := user.Status.KeysLastUsed[k.Fingerprint]; ok {
			v.LastUsedAt = &used.Time
		}
		if c, ok := computers[k.Fingerprint]; ok {
			connected, expires := c.ConnectedAt, c.ExpiresAt
			v.Computer, v.Origin, v.ConnectedAt, v.ExpiresAt, v.Expired = c.Name, c.Origin, &connected, &expires, !now.Before(expires)
		}
		out.Keys = append(out.Keys, v)
	}
	return out
}

// ConnectComputer adds the key a computer generated for itself, replacing the
// key that computer had, and answers the ~/.ssh/config entries that reach
// every workspace of the caller's with it.
func (s *Service) ConnectComputer(ctx context.Context, caller workspace.Caller, origin string, in ConnectComputerInput) (Connected, error) {
	if caller.Workspace != "" && !s.Config.ComputersFromWorkspaces {
		return Connected{}, ErrComputersFromWorkspace
	}
	if !identityFile.MatchString(in.IdentityFile) {
		return Connected{}, ErrIdentityFile
	}
	ttl, err := workspace.ParseComputerTTL(in.ExpiresIn)
	if err != nil {
		return Connected{}, err
	}
	if caller.Workspace != "" {
		origin = fmt.Sprintf("%s, from workspace %s", origin, caller.Workspace)
	}
	return s.connect(ctx, caller.User, in.IdentityFile, func(_ *hatchv1alpha1.User, k workspace.Keys) (workspace.Keys, workspace.Computer, error) {
		return k.Connect(in.Computer, in.PublicKey, origin, s.Now(), ttl)
	})
}

func (s *Service) connect(ctx context.Context, caller workspace.Name, identityFile string, add func(*hatchv1alpha1.User, workspace.Keys) (workspace.Keys, workspace.Computer, error)) (Connected, error) {
	var computer workspace.Computer
	if _, err := s.changeKeysOf(ctx, caller, func(user *hatchv1alpha1.User, k workspace.Keys) (workspace.Keys, error) {
		next, c, err := add(user, k)
		computer = c
		return next, err
	}); err != nil {
		return Connected{}, err
	}
	views, err := s.List(ctx, caller)
	if err != nil {
		return Connected{}, err
	}
	out := Connected{Computer: computer.Name, ExpiresAt: computer.ExpiresAt, Hosts: []string{}}
	for _, w := range views {
		out.SSHConfig += s.Config.SSHConfigEntry(w.Name, identityFile)
		out.Hosts = append(out.Hosts, w.Name)
	}
	out.DesktopApps = control.DesktopApps(out.Hosts)
	return out, nil
}

// DisconnectComputer removes a computer's key.
func (s *Service) DisconnectComputer(ctx context.Context, caller workspace.Caller, in DisconnectComputerInput) (Disconnected, error) {
	if caller.Workspace != "" && !s.Config.ComputersFromWorkspaces {
		return Disconnected{}, ErrComputersFromWorkspace
	}
	computer := in.Computer
	_, err := s.changeKeys(ctx, caller.User, func(k workspace.Keys) (workspace.Keys, error) { return k.Disconnect(computer) })
	return Disconnected{Computer: computer}, err
}
