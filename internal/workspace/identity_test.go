package workspace

import (
	"errors"
	"testing"
)

func TestIdentityOwner(t *testing.T) {
	ada := Identity{Issuer: "https://auth.example.com/", Subject: "ada-sub"}
	users := []Mapping{
		{Name: "ada", Identity: ada},
		{Name: "bob", Identity: Identity{Issuer: "https://auth.example.com/", Subject: "bob-sub"}},
		{Name: "carol", Identity: Identity{Issuer: "https://other.example.com/", Subject: "shared"}},
		{Name: "dave", Identity: Identity{Issuer: "https://other.example.com/", Subject: "shared"}},
	}
	if got, err := IdentityOwner(users, ada); err != nil || got != "ada" {
		t.Errorf("the mapped identity resolved to %q, %v; want ada", got, err)
	}
	refused := map[string]Identity{
		"an unknown subject":                {Issuer: ada.Issuer, Subject: "eve"},
		"a known subject at another issuer": {Issuer: "https://other.example.com/", Subject: "ada-sub"},
		"an issuer differing by a slash":    {Issuer: "https://auth.example.com", Subject: "ada-sub"},
		"an empty identity":                 {},
		"an identity two Users both map":    {Issuer: "https://other.example.com/", Subject: "shared"},
	}
	for name, id := range refused {
		got, err := IdentityOwner(users, id)
		if err == nil {
			t.Errorf("%s resolved to %q; want a refusal", name, got)
		}
	}
	if _, err := IdentityOwner(users, Identity{Issuer: "https://other.example.com/", Subject: "shared"}); !errors.Is(err, ErrIdentityShared) {
		t.Errorf("a shared identity gave %v; want ErrIdentityShared", err)
	}
}
