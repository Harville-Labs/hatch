package workspace_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func line(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func TestParseKeyLine(t *testing.T) {
	key := hatchtest.PublicKey(t)
	plain := line(key)
	cases := []struct {
		name string
		raw  string
		want string
		err  error
	}{
		{"a bare key", plain, plain, nil},
		{"a key with a comment", plain + " ada@laptop", plain + " ada@laptop", nil},
		{"a .pub file's trailing newline and padding", "  " + plain + " work key\n", plain + " work key", nil},
		{"a line with options", `from="10.0.0.1" ` + plain, "", workspace.ErrKeyOptions},
		{"a command option", `command="true" ` + plain, "", workspace.ErrKeyOptions},
		{"two lines", plain + "\n" + line(hatchtest.PublicKey(t)), "", workspace.ErrKeyMalformed},
		{"a carriage return in the comment", plain + " a\rb", "", workspace.ErrKeyMalformed},
		{"garbage", "ssh-ed25519 not-base64!", "", workspace.ErrKeyMalformed},
		{"empty", "", "", workspace.ErrKeyMalformed},
		{"a type the CRD doesn't allow", "ssh-dss " + strings.Fields(plain)[1], "", workspace.ErrKeyMalformed},
		{"longer than the CRD allows", plain + " " + strings.Repeat("x", workspace.MaxKeyLineLen), "", workspace.ErrKeyMalformed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := workspace.ParseKeyLine(c.raw)
			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v; want %v", err, c.err)
			}
			if c.err != nil {
				return
			}
			if got.Line != c.want || got.Fingerprint != ssh.FingerprintSHA256(key) || got.Type != "ssh-ed25519" {
				t.Errorf("ParseKeyLine = %+v; want line %q of type ssh-ed25519 with fingerprint %s", got, c.want, ssh.FingerprintSHA256(key))
			}
		})
	}
}

func TestAddKey(t *testing.T) {
	have, other := hatchtest.PublicKey(t), hatchtest.PublicKey(t)
	lines := []string{line(have) + " laptop"}

	next, err := workspace.AddKey(lines, line(other)+" desk")
	if err != nil || !slices.Equal(next, []string{line(have) + " laptop", line(other) + " desk"}) {
		t.Errorf("adding a new key = %q, %v; want it appended", next, err)
	}
	if lines[0] != line(have)+" laptop" || len(lines) != 1 {
		t.Errorf("AddKey changed its input: %q", lines)
	}
	if _, err := workspace.AddKey(lines, line(have)+" another comment"); !errors.Is(err, workspace.ErrKeyDuplicate) {
		t.Errorf("adding a key already there under another comment: %v; want ErrKeyDuplicate", err)
	}
	if _, err := workspace.AddKey(lines, `command="true" `+line(other)); !errors.Is(err, workspace.ErrKeyOptions) {
		t.Errorf("adding a key with options: %v; want ErrKeyOptions", err)
	}
	full := make([]string, 0, workspace.MaxKeys)
	for range workspace.MaxKeys {
		full = append(full, line(hatchtest.PublicKey(t)))
	}
	if _, err := workspace.AddKey(full, line(other)); !errors.Is(err, workspace.ErrTooManyKeys) {
		t.Errorf("adding a key past %d: %v; want ErrTooManyKeys", workspace.MaxKeys, err)
	}
}

func TestRemoveKey(t *testing.T) {
	a, b := hatchtest.PublicKey(t), hatchtest.PublicKey(t)
	lines := []string{line(a) + " one", line(b), `command="x" ` + line(a)}

	next, err := workspace.RemoveKey(lines, ssh.FingerprintSHA256(a))
	if err != nil || !slices.Equal(next, []string{line(b)}) {
		t.Errorf("removing a = %q, %v; want every line of a gone, with or without options", next, err)
	}
	if _, err := workspace.RemoveKey(lines, ssh.FingerprintSHA256(hatchtest.PublicKey(t))); !errors.Is(err, workspace.ErrKeyNotFound) {
		t.Errorf("removing a key the User doesn't have: %v; want ErrKeyNotFound", err)
	}
	if _, err := workspace.RemoveKey([]string{"garbage"}, ""); !errors.Is(err, workspace.ErrKeyNotFound) {
		t.Errorf("removing the empty fingerprint: %v; want ErrKeyNotFound", err)
	}
	if _, err := workspace.RemoveKey([]string{line(b)}, ssh.FingerprintSHA256(b)); !errors.Is(err, workspace.ErrLastKey) {
		t.Errorf("removing the last key: %v; want ErrLastKey", err)
	}
}

func TestDescribeKeysShowsEveryLineInOrder(t *testing.T) {
	a := hatchtest.PublicKey(t)
	got := workspace.DescribeKeys([]string{line(a) + " laptop", "not a key"})
	want := []workspace.AuthorizedKey{
		{Fingerprint: ssh.FingerprintSHA256(a), Type: "ssh-ed25519", Comment: "laptop", Line: line(a) + " laptop"},
		{Line: "not a key"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("DescribeKeys = %+v; want %+v", got, want)
	}
}
