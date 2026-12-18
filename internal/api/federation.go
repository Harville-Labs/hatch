package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/Harville-Labs/hatch/internal/ci"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	errCIRoute = errors.New("a CI job's token may only list, create, read, change, wait for and delete workspaces, and read their logs and Remote Control")

	signingAlgorithms = []jose.SignatureAlgorithm{jose.RS256, jose.RS384, jose.RS512, jose.PS256, jose.PS384, jose.PS512, jose.ES256, jose.ES384, jose.ES512, jose.EdDSA}
)

// Federation accepts the identity tokens CI jobs get from their platform,
// such as GitHub Actions and GitLab CI, and lets each act as the User of the
// first ci.Rule its issuer and claims match. hatch stores no secret for it: a
// token passes when its issuer's JWKS signed it, its audience is Audience,
// and it hasn't expired.
type Federation struct {
	rules     []ci.Rule
	verifiers map[string]*OIDCVerifier
}

// NewFederation checks tokens from every issuer rules names, each against
// that issuer's discovery document, fetched with client on first use.
func NewFederation(client *http.Client, audience string, rules []ci.Rule) *Federation {
	f := &Federation{rules: rules, verifiers: map[string]*OIDCVerifier{}}
	for _, issuer := range ci.Issuers(rules) {
		f.verifiers[issuer] = &OIDCVerifier{Client: client, Issuer: issuer, Audience: audience}
	}
	return f
}

// verifier returns the verifier of the issuer raw names, or nil when no rule
// trusts that issuer. It reads the issuer without checking the signature,
// only to pick which issuer's keys check it.
func (f *Federation) verifier(raw string) *OIDCVerifier {
	if f == nil {
		return nil
	}
	token, err := jwt.ParseSigned(raw, signingAlgorithms)
	if err != nil {
		return nil
	}
	var claims jwt.Claims
	if err := token.UnsafeClaimsWithoutVerification(&claims); err != nil {
		return nil
	}
	return f.verifiers[claims.Issuer]
}

// identify verifies a token from v's issuer and returns the User a rule maps
// it to, with the job it names as log attributes.
func (f *Federation) identify(ctx context.Context, v *OIDCVerifier, raw string) (workspace.Name, []any, error) {
	token, err := v.idToken(ctx, raw)
	if err != nil {
		return "", nil, err
	}
	var claims map[string]any
	if err := token.Claims(&claims); err != nil {
		return "", nil, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
	}
	job := ci.Job(token.Issuer, claims)
	user, err := ci.Match(f.rules, token.Issuer, claims)
	if err != nil {
		return "", job, fmt.Errorf("%w: %w", errUnmapped, err)
	}
	return user, job, nil
}
