package workspace

import (
	"errors"
	"fmt"
	"regexp"
)

var ErrInvalidName = errors.New("workspace name must be a DNS-1123 label: at most 63 lowercase letters, digits or '-', starting and ending with a letter or digit")

var dns1123Label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

type Name string

func ParseName(s string) (Name, error) {
	if !dns1123Label.MatchString(s) {
		return "", fmt.Errorf("%q: %w", s, ErrInvalidName)
	}
	return Name(s), nil
}

// Reserved is the username that reaches the hatch MCP server instead of a
// workspace, so no workspace may take it.
const Reserved Name = "hatch"
