// Package ci decides which CI jobs may act as which User. An operator lists
// trust rules, each mapping an identity token's issuer and claims, such as a
// GitHub repository or a GitLab project, to one User. A token no rule matches
// is refused.
package ci

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// Rule trusts the tokens Issuer signs whose claims hold every value in
// Claims, and lets them act as User.
type Rule struct {
	Issuer string            `json:"issuer"`
	Claims map[string]string `json:"claims"`
	User   string            `json:"user"`
}

// ScopingClaims name a repository, a project, its owner or the whole
// subject. Every rule pins at least one, so no rule can trust every job an
// issuer such as GitHub signs for.
var ScopingClaims = []string{
	"repository", "repository_id", "repository_owner", "repository_owner_id",
	"project_path", "project_id", "namespace_path", "namespace_id",
	"sub",
}

// JobClaims are the claims logged with every request a CI token makes: where
// the job ran, on which ref, and which run it was.
var JobClaims = []string{
	"repository", "project_path", "ref", "environment",
	"workflow_ref", "run_id", "run_attempt", "pipeline_id", "job_id",
}

// Validate refuses rules the API could not apply safely.
func Validate(rules []Rule) []error {
	var errs []error
	for i, r := range rules {
		at := fmt.Sprintf("ci.rules[%d]", i)
		if u, err := url.Parse(r.Issuer); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, fmt.Errorf("%s.issuer %q must be the issuer's URL exactly as its tokens' iss claim reads, such as https://token.actions.githubusercontent.com", at, r.Issuer))
		}
		if _, err := workspace.ParseName(r.User); err != nil {
			errs = append(errs, fmt.Errorf("%s.user %q isn't a User name: %w", at, r.User, err))
		}
		if !slices.ContainsFunc(ScopingClaims, func(c string) bool { return r.Claims[c] != "" }) {
			errs = append(errs, fmt.Errorf("%s.claims must pin one of %v, such as repository: my-org/my-repo, or the rule would trust every job its issuer signs for", at, ScopingClaims))
		}
		for _, name := range slices.Sorted(maps.Keys(r.Claims)) {
			if r.Claims[name] == "" {
				errs = append(errs, fmt.Errorf("%s.claims.%s is empty; give the value the claim must hold, or leave the claim out", at, name))
			}
		}
	}
	return errs
}

// Issuers lists each issuer the rules trust once.
func Issuers(rules []Rule) []string {
	var out []string
	for _, r := range rules {
		if !slices.Contains(out, r.Issuer) {
			out = append(out, r.Issuer)
		}
	}
	return out
}

var ErrNoRule = errors.New("no CI rule matches the token's issuer and claims")

// Match returns the User of the first rule whose issuer is issuer and whose
// claims the token's claims all hold as strings.
func Match(rules []Rule, issuer string, claims map[string]any) (workspace.Name, error) {
	for _, r := range rules {
		if r.Issuer == issuer && holds(claims, r.Claims) {
			return workspace.Name(r.User), nil
		}
	}
	return "", ErrNoRule
}

func holds(claims map[string]any, want map[string]string) bool {
	for name, value := range want {
		if got, ok := claims[name].(string); !ok || got != value {
			return false
		}
	}
	return true
}

// Job is what a token says about the job it was issued to, as log attributes:
// the issuer and each of JobClaims the token carries.
func Job(issuer string, claims map[string]any) []any {
	attrs := []any{"issuer", issuer}
	for _, name := range JobClaims {
		if v, ok := claims[name]; ok {
			attrs = append(attrs, name, fmt.Sprint(v))
		}
	}
	return attrs
}
