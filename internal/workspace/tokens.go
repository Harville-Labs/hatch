package workspace

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// TokenPrefix starts every API token, so a bearer token can be told from
	// an OpenID Connect ID token without trying both.
	TokenPrefix    = "hatch_"
	TokenTTL       = 30 * 24 * time.Hour
	MaxTokenTTL    = 365 * 24 * time.Hour
	MaxTokens      = 20
	tokenSecretLen = 26
)

var (
	tokenName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]{0,62}$`)
	tokenPattern = regexp.MustCompile(`^hatch_(app_)?[A-Z2-7]{26}$`)

	ErrTokenName     = errors.New("the token's name must be 1 to 63 letters, digits, spaces, '.', '_' or '-', starting with a letter or digit, such as grok-bot")
	ErrTokenTTL      = fmt.Errorf("expiresIn must be a Go duration from 1h to %s (a year), such as 720h", MaxTokenTTL)
	ErrTokenExists   = errors.New("you have a token with that name; revoke it first or pick another name")
	ErrTooManyTokens = fmt.Errorf("you have %d tokens, the most a User may have; revoke one first", MaxTokens)
	ErrNoToken       = errors.New("you have no token with that name")
	ErrTokenUnknown  = errors.New("no User has this API token, or it expired")
)

// APIToken is one token a User made, or an app they connected holds, known by
// the hash of its secret. Only an app's has Scopes.
type APIToken struct {
	Name      string
	Hash      string
	CreatedAt time.Time
	ExpiresAt time.Time
	Scopes    []Scope
}

// IsToken reports whether raw has the shape of an API token.
func IsToken(raw string) bool {
	return strings.HasPrefix(raw, TokenPrefix)
}

// WellFormed reports whether raw could be a token hatch made, so a malformed
// one is refused before any User is read.
func WellFormed(raw string) bool {
	return tokenPattern.MatchString(raw)
}

// HashToken is the hex SHA-256 of a token, the only form hatch keeps.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// NewToken makes a token from secret, 26 base32 characters such as
// crypto/rand.Text gives: 130 random bits.
func NewToken(secret string) (string, error) {
	raw := TokenPrefix + secret
	if len(secret) != tokenSecretLen || !tokenPattern.MatchString(raw) {
		return "", errors.New("a token's secret must be 26 base32 characters")
	}
	return raw, nil
}

// ParseTokenTTL reads expiresIn: empty means TokenTTL.
func ParseTokenTTL(raw string) (time.Duration, error) {
	if raw == "" {
		return TokenTTL, nil
	}
	ttl, err := time.ParseDuration(raw)
	if err != nil || ttl < time.Hour || ttl > MaxTokenTTL {
		return 0, ErrTokenTTL
	}
	return ttl, nil
}

// AddToken adds a token named name that expires ttl after now, and drops
// the User's expired tokens.
func AddToken(tokens []APIToken, name, hash string, now time.Time, ttl time.Duration) ([]APIToken, APIToken, error) {
	if !tokenName.MatchString(name) {
		return nil, APIToken{}, ErrTokenName
	}
	kept := unexpired(tokens, now)
	if slices.ContainsFunc(kept, func(t APIToken) bool { return t.Name == name }) {
		return nil, APIToken{}, ErrTokenExists
	}
	if len(kept) >= MaxTokens {
		return nil, APIToken{}, ErrTooManyTokens
	}
	t := APIToken{Name: name, Hash: hash, CreatedAt: now.UTC().Truncate(time.Second), ExpiresAt: now.Add(ttl).UTC().Truncate(time.Second)}
	return append(kept, t), t, nil
}

func unexpired(tokens []APIToken, now time.Time) []APIToken {
	return slices.DeleteFunc(slices.Clone(tokens), func(t APIToken) bool { return !now.Before(t.ExpiresAt) })
}

// RevokeToken removes the token named name.
func RevokeToken(tokens []APIToken, name string) ([]APIToken, error) {
	i := slices.IndexFunc(tokens, func(t APIToken) bool { return t.Name == name })
	if i < 0 {
		return nil, ErrNoToken
	}
	return slices.Delete(slices.Clone(tokens), i, i+1), nil
}

// TokenHolder is a User's tokens, as TokenOwner searches them.
type TokenHolder struct {
	Name   Name
	Tokens []APIToken
}

// TokenOwner names the one User holding an unexpired token whose hash is
// hash, comparing every hash in constant time.
func TokenOwner(holders []TokenHolder, hash string, now time.Time) (Name, APIToken, error) {
	var found Name
	var token APIToken
	matches := 0
	for _, h := range holders {
		for _, t := range h.Tokens {
			if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(hash)) == 1 && now.Before(t.ExpiresAt) {
				found, token = h.Name, t
				matches++
			}
		}
	}
	if matches != 1 {
		return "", APIToken{}, ErrTokenUnknown
	}
	return found, token, nil
}
