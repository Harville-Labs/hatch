package workspace

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

// KeyLinePattern is the User CRD's pattern for one spec.sshKeys entry. A
// test holds it equal to the generated CRD's, so a line AddKey accepts is
// one the API server accepts.
const KeyLinePattern = `^(ssh-ed25519|sk-ssh-ed25519@openssh\.com|ecdsa-sha2-nistp(256|384|521)|sk-ecdsa-sha2-nistp256@openssh\.com|ssh-rsa) [A-Za-z0-9+/]+={0,3}( [^\r\n]*)?$`

const (
	MaxKeys       = 32
	MaxKeyLineLen = 16384
)

var (
	keyLine = regexp.MustCompile(KeyLinePattern)

	ErrKeyMalformed = errors.New("the key must be one authorized_keys line, `<type> <base64> [comment]`, of type ssh-ed25519, ecdsa-sha2-nistp256/384/521, ssh-rsa, or their sk- security key forms; paste the contents of your .pub file")
	ErrKeyOptions   = errors.New("the key has authorized_keys options (such as from= or command=), which hatch never honors; paste the line without them")
	ErrKeyDuplicate = errors.New("you already have this key")
	ErrTooManyKeys  = fmt.Errorf("you have %d keys, the most a User may have; remove one first", MaxKeys)
	ErrKeyNotFound  = errors.New("you have no key with that fingerprint")
	ErrLastKey      = errors.New("you can't remove your last key: a User needs at least one; add another first")
)

// AuthorizedKey describes one of a User's sshKeys lines. A line that doesn't
// parse has an empty Fingerprint and Type, and can't log in.
type AuthorizedKey struct {
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Comment     string `json:"comment"`
	Line        string `json:"line"`
}

// ParseKeyLine parses one authorized_keys line for adding to a User, and
// returns it in the form the CRD stores: type, base64, and the comment if any,
// each separated by one space.
func ParseKeyLine(raw string) (AuthorizedKey, error) {
	if len(raw) > MaxKeyLineLen {
		return AuthorizedKey{}, fmt.Errorf("%w: it is longer than %d bytes", ErrKeyMalformed, MaxKeyLineLen)
	}
	line := strings.TrimSpace(raw)
	if strings.ContainsAny(line, "\r\n") {
		return AuthorizedKey{}, fmt.Errorf("%w: add one key at a time", ErrKeyMalformed)
	}
	key, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return AuthorizedKey{}, ErrKeyMalformed
	}
	if len(options) > 0 {
		return AuthorizedKey{}, ErrKeyOptions
	}
	normal := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	if comment != "" {
		normal += " " + comment
	}
	if !keyLine.MatchString(normal) || len(normal) > MaxKeyLineLen {
		return AuthorizedKey{}, ErrKeyMalformed
	}
	return AuthorizedKey{Fingerprint: ssh.FingerprintSHA256(key), Type: key.Type(), Comment: comment, Line: normal}, nil
}

// DescribeKeys describes every line, in order.
func DescribeKeys(lines []string) []AuthorizedKey {
	keys := make([]AuthorizedKey, 0, len(lines))
	for _, line := range lines {
		keys = append(keys, describe(line))
	}
	return keys
}

func describe(line string) AuthorizedKey {
	key, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return AuthorizedKey{Line: line}
	}
	return AuthorizedKey{Fingerprint: ssh.FingerprintSHA256(key), Type: key.Type(), Comment: comment, Line: line}
}

// AddKey returns lines with raw added at the end.
func AddKey(lines []string, raw string) ([]string, error) {
	key, err := ParseKeyLine(raw)
	if err != nil {
		return nil, err
	}
	for _, have := range DescribeKeys(lines) {
		if have.Fingerprint == key.Fingerprint {
			return nil, fmt.Errorf("%s: %w", key.Fingerprint, ErrKeyDuplicate)
		}
	}
	if len(lines) >= MaxKeys {
		return nil, ErrTooManyKeys
	}
	return append(lines[:len(lines):len(lines)], key.Line), nil
}

// RemoveKey returns lines without every line whose key has fingerprint.
func RemoveKey(lines []string, fingerprint string) ([]string, error) {
	if fingerprint == "" {
		return nil, ErrKeyNotFound
	}
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if describe(line).Fingerprint != fingerprint {
			kept = append(kept, line)
		}
	}
	switch {
	case len(kept) == len(lines):
		return nil, fmt.Errorf("%s: %w", fingerprint, ErrKeyNotFound)
	case len(kept) == 0:
		return nil, ErrLastKey
	}
	return kept, nil
}
