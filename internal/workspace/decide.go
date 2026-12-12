package workspace

import (
	"bytes"
	"errors"
	"net/netip"

	"golang.org/x/crypto/ssh"
)

const (
	Label                    = "hatch.harville.dev/workspace"
	AuthorizedKeysAnnotation = "hatch.harville.dev/authorized-keys"
)

var (
	ErrNotFound         = errors.New("no workspace with that name")
	ErrNotWorkspace     = errors.New("sandbox is not labeled " + Label + "=true")
	ErrKeyNotAuthorized = errors.New("key is not listed in the workspace's " + AuthorizedKeysAnnotation + " annotation")
	ErrExpired          = errors.New("workspace passed its shutdownTime")
)

type Mode int

const (
	Running Mode = iota
	Suspended
)

type Observation struct {
	Exists         bool
	Labeled        bool
	AuthorizedKeys string
	Mode           Mode
	Ready          bool
	Expired        bool
	PodIP          netip.Addr
}

type Action interface{ action() }

type (
	Resume  struct{}
	Wait    struct{}
	Connect struct{ PodIP netip.Addr }
	Refuse  struct{ Err error }
)

func (Resume) action()  {}
func (Wait) action()    {}
func (Connect) action() {}
func (Refuse) action()  {}

func Decide(o Observation, key ssh.PublicKey) Action {
	switch {
	case !o.Exists:
		return Refuse{ErrNotFound}
	case !o.Labeled:
		return Refuse{ErrNotWorkspace}
	case !authorized(o.AuthorizedKeys, key):
		return Refuse{ErrKeyNotAuthorized}
	case o.Expired:
		return Refuse{ErrExpired}
	case o.Mode == Suspended:
		return Resume{}
	case o.Ready && o.PodIP.IsValid():
		return Connect{o.PodIP}
	default:
		return Wait{}
	}
}

func Settled(a Action) bool {
	switch a.(type) {
	case Connect, Refuse:
		return true
	default:
		return false
	}
}

func authorized(authorizedKeys string, key ssh.PublicKey) bool {
	want := key.Marshal()
	rest := []byte(authorizedKeys)
	for len(rest) > 0 {
		listed, _, options, next, err := ssh.ParseAuthorizedKey(rest)
		if err != nil {
			return false
		}
		if len(options) == 0 && bytes.Equal(listed.Marshal(), want) {
			return true
		}
		rest = next
	}
	return false
}
