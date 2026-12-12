package workspace

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/ssh"
)

var ErrKeyShared = errors.New("key is listed by more than one User, so it can't say who is calling")

// KeyOwner names the one User whose sshKeys hold key.
func KeyOwner(users []Owner, key ssh.PublicKey) (Name, error) {
	var found []Name
	for _, u := range users {
		if owns(u.Keys, key) {
			found = append(found, u.Name)
		}
	}
	switch len(found) {
	case 0:
		return "", ErrKeyNotAuthorized
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("%w: %v", ErrKeyShared, found)
	}
}
