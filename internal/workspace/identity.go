package workspace

import (
	"errors"
	"fmt"
)

var (
	ErrIdentityNotMapped = errors.New("no User maps this OpenID Connect identity")
	ErrIdentityShared    = errors.New("identity is mapped by more than one User, so it can't say who is calling")
)

// Identity is one account at one OpenID Connect provider.
type Identity struct {
	Issuer  string
	Subject string
}

// Mapping is the Identity a User's spec.oidc names.
type Mapping struct {
	Name     Name
	Identity Identity
}

// IdentityOwner names the one User that maps id.
func IdentityOwner(users []Mapping, id Identity) (Name, error) {
	var found []Name
	for _, u := range users {
		if u.Identity == id {
			found = append(found, u.Name)
		}
	}
	switch len(found) {
	case 0:
		return "", ErrIdentityNotMapped
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("%w: %v", ErrIdentityShared, found)
	}
}
