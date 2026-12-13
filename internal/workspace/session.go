package workspace

import (
	"time"

	"golang.org/x/crypto/ssh"
)

// UseInterval is how often the gateway records that a key logged in. A login
// within UseInterval of the recorded one writes nothing.
const UseInterval = time.Hour

// A Session is one login the gateway piped: the username it logged in as, the
// key it signed with, and whom that key spoke for: the workspace's owner, or
// the hatch API caller.
type Session struct {
	Login Name
	Key   ssh.PublicKey
	As    string
}

// KeyOwner is the User whose sshKeys hold the session's key. A workspace's
// MCP key belongs to no User.
func (s Session) KeyOwner() (Name, bool) {
	if s.Login != Reserved {
		return Name(s.As), true
	}
	caller, err := ParseCaller(s.As)
	if err != nil || caller.Workspace != "" {
		return "", false
	}
	return caller.User, true
}

// Grants is everything that decides who may log in now: every User with the
// keys that may log in, the owner label of every workspace, and the
// workspaces' MCP keys.
type Grants struct {
	Users      []Owner
	Workspaces map[Name]Name
	MCPKeys    []WorkspaceKey
}

// Caller names who key speaks for at the hatch API.
func (g Grants) Caller(key ssh.PublicKey) (Caller, error) {
	return KeyCaller(g.Users, g.MCPKeys, key)
}

// Allows reports whether s could log in again as whom it logged in as: its
// key was not removed, expired or moved to someone else since.
func (g Grants) Allows(s Session) bool {
	if s.Login == Reserved {
		caller, err := g.Caller(s.Key)
		return err == nil && caller.String() == s.As
	}
	owner, ok := g.Workspaces[s.Login]
	if !ok || string(owner) != s.As {
		return false
	}
	for _, u := range g.Users {
		if u.Name == owner {
			return u.Exists && owns(u.Keys, s.Key)
		}
	}
	return false
}

// UseDue reports whether a login at now should be recorded, given when the
// key's last login was recorded. A zero last means never.
func UseDue(last, now time.Time) bool {
	return last.IsZero() || now.Sub(last) >= UseInterval
}

// UsePatch is the change to a User's keysLastUsed that records fingerprint's
// login at now: its time, and nil for each recorded key no longer in lines,
// so removed keys don't pile up. It is nil when the key's login was recorded
// less than UseInterval ago.
func UsePatch(lines []string, lastUsed map[string]time.Time, fingerprint string, now time.Time) map[string]*time.Time {
	if !UseDue(lastUsed[fingerprint], now) {
		return nil
	}
	current := map[string]bool{}
	for _, k := range DescribeKeys(lines) {
		current[k.Fingerprint] = true
	}
	at := now.UTC().Truncate(time.Second)
	patch := map[string]*time.Time{fingerprint: &at}
	for fp := range lastUsed {
		if !current[fp] && fp != fingerprint {
			patch[fp] = nil
		}
	}
	return patch
}
