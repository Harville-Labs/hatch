package workspace

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Scope is one thing an app may do as the User who connected it.
type Scope string

const (
	ScopeRead       Scope = "read"
	ScopeWorkspaces Scope = "workspaces"
	ScopeTasks      Scope = "tasks"
	ScopeSSH        Scope = "ssh"
)

const (
	// AppTokenPrefix starts an app's token, so one whose scopes are missing
	// is refused instead of taken for a User's own token.
	AppTokenPrefix = TokenPrefix + "app_"
	// AppTokenTTL is how long an app stays connected. It is no longer than
	// MaxComputerTTL, so the app's SSH key can last as long as its token.
	AppTokenTTL = 90 * 24 * time.Hour
	maxAppName  = 40
	appOrigin   = "connected app "
)

// Scopes is every scope, in the order hatch lists them.
var Scopes = []Scope{ScopeRead, ScopeWorkspaces, ScopeTasks, ScopeSSH}

var (
	ErrAppName      = fmt.Errorf("client_id must be the app's name: 1 to %d letters, digits, spaces, '.', '_' or '-', starting with a letter or digit, such as Scuttle", maxAppName)
	ErrScope        = errors.New("scope must be a space-separated list of read, workspaces, tasks and ssh")
	ErrComputerHeld = errors.New("another app or computer uses that name or key; disconnect the app that has it, or pick another computer name and make a new key")
)

// ParseAppName checks what an app calls itself.
func ParseAppName(raw string) (string, error) {
	if len(raw) > maxAppName || !tokenName.MatchString(raw) {
		return "", ErrAppName
	}
	return raw, nil
}

// ParseScopes reads a space-separated list of scopes.
func ParseScopes(raw string) ([]Scope, error) {
	asked := strings.Fields(raw)
	for _, s := range asked {
		if !slices.Contains(Scopes, Scope(s)) {
			return nil, fmt.Errorf("%q: %w", s, ErrScope)
		}
	}
	if len(asked) == 0 {
		return nil, ErrScope
	}
	return slices.DeleteFunc(slices.Clone(Scopes), func(s Scope) bool { return !slices.Contains(asked, string(s)) }), nil
}

// IsAppToken reports whether raw has the shape of an app's token.
func IsAppToken(raw string) bool {
	return strings.HasPrefix(raw, AppTokenPrefix)
}

// NewAppToken makes an app's token from secret, as NewToken does a User's.
func NewAppToken(secret string) (string, error) {
	raw, err := NewToken(secret)
	return AppTokenPrefix + strings.TrimPrefix(raw, TokenPrefix), err
}

// AddApp adds a token for app, named after it with a number when the User has
// a token of that name.
func AddApp(tokens []APIToken, app, hash string, scopes []Scope, now time.Time) ([]APIToken, APIToken, error) {
	tokens = unexpired(tokens, now)
	name := app
	for n := 2; slices.ContainsFunc(tokens, func(t APIToken) bool { return t.Name == name }); n++ {
		name = fmt.Sprintf("%s %d", app, n)
	}
	next, made, err := AddToken(tokens, name, hash, now, AppTokenTTL)
	if err != nil {
		return nil, APIToken{}, err
	}
	made.Scopes = scopes
	next[len(next)-1] = made
	return next, made, nil
}

// ConnectApp adds the key of a computer that the app holding token runs on.
// The key ends with the token, and the app can't take over a computer or key
// it didn't connect.
func (k Keys) ConnectApp(token APIToken, name, rawKey string, now time.Time) (Keys, Computer, error) {
	key, err := ParseKeyLine(rawKey)
	if err != nil {
		return Keys{}, Computer{}, err
	}
	origin := clip(appOrigin + token.Name)
	if slices.ContainsFunc(k.Computers, func(c Computer) bool {
		return c.Origin != origin && now.Before(c.ExpiresAt) && (c.Name == name || c.Fingerprint == key.Fingerprint)
	}) {
		return Keys{}, Computer{}, ErrComputerHeld
	}
	return k.Connect(name, rawKey, origin, now, token.ExpiresAt.Sub(now))
}

// DisconnectApp drops every key the app holding token connected. A User keeps
// at least one key line, so when the app's are the only ones, the last stays
// but expires now.
func (k Keys) DisconnectApp(token APIToken, now time.Time) Keys {
	theirs := map[string]bool{}
	var next Keys
	for _, c := range k.Computers {
		if c.Origin == clip(appOrigin+token.Name) {
			theirs[c.Fingerprint] = true
			continue
		}
		next.Computers = append(next.Computers, c)
	}
	for _, line := range k.Lines {
		if !theirs[describe(line).Fingerprint] {
			next.Lines = append(next.Lines, line)
		}
	}
	if len(next.Lines) > 0 || len(k.Lines) == 0 {
		return next
	}
	last := k.Lines[len(k.Lines)-1]
	next.Lines = []string{last}
	for _, c := range k.Computers {
		if c.Fingerprint == describe(last).Fingerprint {
			c.ExpiresAt = now.UTC()
			next.Computers = append(next.Computers, c)
		}
	}
	return next
}
