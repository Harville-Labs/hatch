package workspace

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"
	"unicode"
)

const (
	// ComputerTTL is how long a key connect_computer adds works unless the
	// caller asks for less. Connecting the same computer again renews it.
	ComputerTTL    = 30 * 24 * time.Hour
	MaxComputerTTL = 90 * 24 * time.Hour
	maxOrigin      = 256
)

var (
	computerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

	ErrComputerName     = errors.New("the computer's name must be 1 to 63 letters, digits, '.', '_' or '-', starting with a letter or digit, such as its hostname")
	ErrComputerTTL      = fmt.Errorf("expiresIn must be a Go duration from 1h to %s, such as 720h", MaxComputerTTL)
	ErrKeyNotAComputers = errors.New("this key is already one of yours without an expiry, from the web app or an administrator; generate a new key for this computer")
	ErrNoComputer       = errors.New("you have no connected computer with that name")
)

// A Computer is one computer the User connected with connect_computer: its
// key's fingerprint, what connected it, and when the key stops working.
type Computer struct {
	Name        string
	Fingerprint string
	Origin      string
	ConnectedAt time.Time
	ExpiresAt   time.Time
}

// Keys is a User's sshKeys lines and the computers some of them belong to.
type Keys struct {
	Lines     []string
	Computers []Computer
}

// Active is the lines that may log in at now: every line, except a
// computer's whose key has expired.
func (k Keys) Active(now time.Time) []string {
	expired := map[string]bool{}
	for _, c := range k.Computers {
		if !now.Before(c.ExpiresAt) {
			expired[c.Fingerprint] = true
		}
	}
	active := make([]string, 0, len(k.Lines))
	for _, line := range k.Lines {
		if !expired[describe(line).Fingerprint] {
			active = append(active, line)
		}
	}
	return active
}

// ParseComputerTTL reads expiresIn: empty means ComputerTTL.
func ParseComputerTTL(raw string) (time.Duration, error) {
	if raw == "" {
		return ComputerTTL, nil
	}
	ttl, err := time.ParseDuration(raw)
	if err != nil || ttl < time.Hour || ttl > MaxComputerTTL {
		return 0, ErrComputerTTL
	}
	return ttl, nil
}

// Connect adds rawKey as computer name's key, replacing the key that
// computer had, and drops the keys of other computers that expired. Connecting
// a computer again with the same key renews it.
func (k Keys) Connect(name, rawKey, origin string, now time.Time, ttl time.Duration) (Keys, Computer, error) {
	if !computerName.MatchString(name) {
		return Keys{}, Computer{}, ErrComputerName
	}
	key, err := ParseKeyLine(rawKey)
	if err != nil {
		return Keys{}, Computer{}, err
	}
	if !slices.ContainsFunc(k.Computers, func(c Computer) bool { return c.Fingerprint == key.Fingerprint }) &&
		slices.ContainsFunc(DescribeKeys(k.Lines), func(a AuthorizedKey) bool { return a.Fingerprint == key.Fingerprint }) {
		return Keys{}, Computer{}, ErrKeyNotAComputers
	}
	drop := map[string]bool{key.Fingerprint: true}
	var computers []Computer
	for _, c := range k.Computers {
		if c.Name == name || c.Fingerprint == key.Fingerprint || !now.Before(c.ExpiresAt) {
			drop[c.Fingerprint] = true
			continue
		}
		computers = append(computers, c)
	}
	var lines []string
	for _, line := range k.Lines {
		if !drop[describe(line).Fingerprint] {
			lines = append(lines, line)
		}
	}
	if len(lines) >= MaxKeys {
		return Keys{}, Computer{}, ErrTooManyKeys
	}
	c := Computer{Name: name, Fingerprint: key.Fingerprint, Origin: clip(origin), ConnectedAt: now.UTC(), ExpiresAt: now.Add(ttl).UTC()}
	return Keys{Lines: append(lines, key.Line), Computers: append(computers, c)}, c, nil
}

// Disconnect removes computer name and its key.
func (k Keys) Disconnect(name string) (Keys, error) {
	i := slices.IndexFunc(k.Computers, func(c Computer) bool { return c.Name == name })
	if i < 0 {
		return Keys{}, fmt.Errorf("%q: %w", name, ErrNoComputer)
	}
	return k.Remove(k.Computers[i].Fingerprint)
}

// Remove removes every line whose key has fingerprint, and the computer it
// belonged to.
func (k Keys) Remove(fingerprint string) (Keys, error) {
	lines, err := RemoveKey(k.Lines, fingerprint)
	if err != nil {
		return Keys{}, err
	}
	computers := slices.DeleteFunc(slices.Clone(k.Computers), func(c Computer) bool { return c.Fingerprint == fingerprint })
	return Keys{Lines: lines, Computers: computers}, nil
}

// Add adds rawKey with no expiry, as the web app's keys form does.
func (k Keys) Add(rawKey string) (Keys, error) {
	lines, err := AddKey(k.Lines, rawKey)
	if err != nil {
		return Keys{}, err
	}
	return Keys{Lines: lines, Computers: k.Computers}, nil
}

func clip(origin string) string {
	clean := []rune{}
	for _, r := range origin {
		if unicode.IsPrint(r) {
			clean = append(clean, r)
		}
	}
	if len(clean) > maxOrigin {
		clean = clean[:maxOrigin]
	}
	return string(clean)
}
