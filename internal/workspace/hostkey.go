package workspace

import (
	"bytes"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

const HostKeyAnnotation = "hatch.harville.dev/host-key"

var (
	ErrHostKeyChanged    = errors.New("workspace host key differs from the one in its " + HostKeyAnnotation + " annotation; if the change is expected, delete the annotation and the next login pins the new key")
	ErrHostKeyUnreadable = errors.New(HostKeyAnnotation + " annotation is not one public key in authorized_keys format; delete it and the next login pins the workspace's current key")
)

// HostKeyPin is the host key pinned on a workspace's Sandbox. Unpinned
// workspaces pin the first key they present.
type HostKeyPin struct {
	Pinned bool
	Line   string
}

// CheckHostKey decides whether a workspace that presented key may be trusted,
// and whether key must be pinned because none is yet.
func CheckHostKey(pin HostKeyPin, key ssh.PublicKey) (learn bool, err error) {
	if !pin.Pinned {
		return true, nil
	}
	pinned, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(pin.Line))
	if err != nil || len(options) > 0 || len(bytes.TrimSpace(rest)) > 0 {
		return false, ErrHostKeyUnreadable
	}
	if !bytes.Equal(pinned.Marshal(), key.Marshal()) {
		return false, ErrHostKeyChanged
	}
	return false, nil
}

func HostKeyLine(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}
