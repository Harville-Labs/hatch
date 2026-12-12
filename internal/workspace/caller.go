package workspace

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// MCPKeyAnnotation holds, on a workspace's Sandbox, the public key of the
// credential hatch minted for that workspace: it reaches the hatch API as the
// workspace's owner, and no workspace's sshd.
const MCPKeyAnnotation = "hatch.harville.dev/mcp-key"

var ErrKeyShared = errors.New("key is listed by more than one User or workspace, so it can't say who is calling")

// Caller is who an MCP session acts for: a User, and the workspace whose key
// it signed in with when it came from inside one.
type Caller struct {
	User      Name
	Workspace Name
}

// String is the username the gateway gives the hatch API: the User, or
// <user>/<workspace>.
func (c Caller) String() string {
	if c.Workspace == "" {
		return string(c.User)
	}
	return string(c.User) + "/" + string(c.Workspace)
}

func ParseCaller(s string) (Caller, error) {
	user, ws, scoped := strings.Cut(s, "/")
	u, err := ParseName(user)
	if err != nil || !scoped {
		return Caller{User: u}, err
	}
	w, err := ParseName(ws)
	if err != nil {
		return Caller{}, err
	}
	return Caller{User: u, Workspace: w}, nil
}

// WorkspaceKey is one workspace's MCP key line and owner, read from its Sandbox.
type WorkspaceKey struct {
	Workspace Name
	Owner     Name
	Line      string
}

// KeyCaller names who key speaks for at the hatch API: the one User whose
// sshKeys hold it, or the one workspace whose MCP key it is, acting for that
// workspace's owner. A workspace whose owner has no User speaks for no one.
func KeyCaller(users []Owner, workspaces []WorkspaceKey, key ssh.PublicKey) (Caller, error) {
	var found []Caller
	exists := map[Name]bool{}
	for _, u := range users {
		exists[u.Name] = u.Exists
		if owns(u.Keys, key) {
			found = append(found, Caller{User: u.Name})
		}
	}
	for _, w := range workspaces {
		if exists[w.Owner] && owns(ParseKeys([]string{w.Line}), key) {
			found = append(found, Caller{User: w.Owner, Workspace: w.Workspace})
		}
	}
	switch len(found) {
	case 0:
		return Caller{}, ErrKeyNotAuthorized
	case 1:
		return found[0], nil
	default:
		return Caller{}, fmt.Errorf("%w: %v", ErrKeyShared, found)
	}
}
