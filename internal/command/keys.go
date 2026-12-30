package command

import (
	"fmt"
	"strings"
)

type key struct{ name, bytes string }

var keys = []key{
	{"enter", "\r"},
	{"tab", "\t"},
	{"escape", "\x1b"},
	{"backspace", "\x7f"},
	{"up", "\x1b[A"},
	{"down", "\x1b[B"},
	{"right", "\x1b[C"},
	{"left", "\x1b[D"},
	{"ctrl-c", "\x03"},
	{"ctrl-d", "\x04"},
	{"ctrl-z", "\x1a"},
}

// KeyNames lists the keys TypeInput takes.
func KeyNames() []string {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.name
	}
	return names
}

func keystrokes(in TypeInput) (string, error) {
	typed := in.Input
	if in.Key != "" {
		pressed, err := keyBytes(in.Key)
		if err != nil {
			return "", err
		}
		typed += pressed
	}
	if in.Enter {
		typed += keys[0].bytes
	}
	if typed == "" {
		return "", fmt.Errorf("%w: give input, key or enter", ErrInvalid)
	}
	if len(typed) > MaxInput {
		return "", fmt.Errorf("%w: input holds at most %d KiB a call; put longer text in a file with write_file", ErrInvalid, MaxInput>>10)
	}
	return typed, nil
}

func keyBytes(name string) (string, error) {
	for _, k := range keys {
		if k.name == name {
			return k.bytes, nil
		}
	}
	return "", fmt.Errorf("%w: key must be one of %s", ErrInvalid, strings.Join(KeyNames(), ", "))
}
