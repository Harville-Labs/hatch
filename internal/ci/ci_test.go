package ci_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/ci"
)

const github = "https://token.actions.githubusercontent.com"

var rules = []ci.Rule{
	{Issuer: github, Claims: map[string]string{"repository": "acme/app", "ref": "refs/heads/main"}, User: "ada"},
	{Issuer: github, Claims: map[string]string{"repository_owner": "acme", "environment": "agents"}, User: "bob"},
	{Issuer: "https://gitlab.example.com", Claims: map[string]string{"project_path": "acme/app"}, User: "carol"},
}

func TestMatch(t *testing.T) {
	tests := []struct {
		name   string
		issuer string
		claims map[string]any
		want   string
	}{
		{"a repository and ref the first rule names", github, map[string]any{"repository": "acme/app", "ref": "refs/heads/main"}, "ada"},
		{"the first matching rule wins", github, map[string]any{"repository": "acme/app", "repository_owner": "acme", "ref": "refs/heads/main", "environment": "agents"}, "ada"},
		{"an owner-wide rule matches another repository of the owner", github, map[string]any{"repository": "acme/other", "repository_owner": "acme", "environment": "agents"}, "bob"},
		{"a GitLab project", "https://gitlab.example.com", map[string]any{"project_path": "acme/app"}, "carol"},
		{"another ref", github, map[string]any{"repository": "acme/app", "ref": "refs/heads/feature"}, ""},
		{"another owner", github, map[string]any{"repository": "evil/app", "repository_owner": "evil", "environment": "agents"}, ""},
		{"a claim the rule needs is missing", github, map[string]any{"repository": "acme/app"}, ""},
		{"a non-string claim never matches", github, map[string]any{"repository": "acme/app", "ref": []string{"refs/heads/main"}}, ""},
		{"the right claims from another issuer", "https://token.example.com", map[string]any{"repository": "acme/app", "ref": "refs/heads/main"}, ""},
		{"an issuer that differs by a trailing slash", github + "/", map[string]any{"repository": "acme/app", "ref": "refs/heads/main"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ci.Match(rules, tt.issuer, tt.claims)
			if tt.want == "" {
				if !errors.Is(err, ci.ErrNoRule) {
					t.Fatalf("Match = %q, %v; want ErrNoRule", got, err)
				}
				return
			}
			if err != nil || string(got) != tt.want {
				t.Fatalf("Match = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestNoRulesTrustNothing(t *testing.T) {
	if _, err := ci.Match(nil, github, map[string]any{"repository": "acme/app"}); !errors.Is(err, ci.ErrNoRule) {
		t.Fatalf("Match with no rules = %v, want ErrNoRule", err)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		rule ci.Rule
		want string
	}{
		{"a rule with no claims", ci.Rule{Issuer: github, User: "ada"}, "must pin one of"},
		{"a rule that pins only a ref", ci.Rule{Issuer: github, Claims: map[string]string{"ref": "refs/heads/main"}, User: "ada"}, "must pin one of"},
		{"an empty claim value", ci.Rule{Issuer: github, Claims: map[string]string{"repository": "acme/app", "ref": ""}, User: "ada"}, "ci.rules[0].claims.ref is empty"},
		{"an issuer that isn't a URL", ci.Rule{Issuer: "github", Claims: map[string]string{"repository": "acme/app"}, User: "ada"}, "ci.rules[0].issuer"},
		{"a user that isn't a User name", ci.Rule{Issuer: github, Claims: map[string]string{"repository": "acme/app"}, User: "Ada"}, `ci.rules[0].user "Ada"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := ci.Validate([]ci.Rule{tt.rule})
			if err := errors.Join(errs...); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate = %v, want an error mentioning %q", err, tt.want)
			}
		})
	}
	if errs := ci.Validate(rules); len(errs) != 0 {
		t.Fatalf("Validate refused good rules: %v", errs)
	}
}

func TestJobNamesTheRunForTheLog(t *testing.T) {
	got := ci.Job(github, map[string]any{"repository": "acme/app", "ref": "refs/heads/main", "run_id": "42", "actor": "someone"})
	want := []any{"issuer", github, "repository", "acme/app", "ref", "refs/heads/main", "run_id", "42"}
	if len(got) != len(want) {
		t.Fatalf("Job = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Job = %v, want %v", got, want)
		}
	}
}
