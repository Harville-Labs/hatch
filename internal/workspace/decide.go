package workspace

import (
	"bytes"
	"errors"
	"net/netip"

	"golang.org/x/crypto/ssh"
)

const (
	Label      = "hatch.harville.dev/workspace"
	OwnerLabel = "hatch.harville.dev/owner"
	// BuildLabel marks an image build's Job and pod. A build pod also carries
	// Label, so the workspace NetworkPolicy and admission checks cover it.
	BuildLabel = "hatch.harville.dev/build"
	// LoginLabel names the harness a login pod's Job logs in or out. A login
	// pod also carries Label, so the workspace NetworkPolicy and admission
	// checks cover it.
	LoginLabel       = "hatch.harville.dev/login"
	LoginActionLabel = "hatch.harville.dev/login-action"
	// ModelProbeLabel names the model server a probe pod's Job asks for its
	// models. A probe pod also carries Label, so it reaches only what a
	// workspace can.
	ModelProbeLabel = "hatch.harville.dev/model-probe"
	// RemoteControlAnnotation lists, comma-separated, the harnesses whose
	// Remote Control a workspace runs.
	RemoteControlAnnotation = "hatch.harville.dev/remote-control"
)

var (
	ErrNotFound         = errors.New("no workspace with that name")
	ErrNotWorkspace     = errors.New("sandbox is not labeled " + Label + "=true")
	ErrNoOwner          = errors.New("sandbox has no valid " + OwnerLabel + " label")
	ErrOwnerNotFound    = errors.New("the workspace's owner has no User object")
	ErrKeyNotAuthorized = errors.New("key is not one of the owner User's sshKeys")
	ErrExpired          = errors.New("workspace passed its shutdownTime")
)

type Mode int

const (
	Running Mode = iota
	Suspended
)

type Observation struct {
	Exists  bool
	Labeled bool
	Owner   Owner
	Mode    Mode
	Ready   bool
	Expired bool
	PodIP   netip.Addr
	HostKey HostKeyPin
}

// Owner is the User a workspace's owner label names. Name is empty when the
// label is missing or invalid; Exists is false when no such User exists.
type Owner struct {
	Name   Name
	Exists bool
	Keys   []ssh.PublicKey
}

// Login is one public-key offer. Proven means the client has signed with Key
// on this connection; an unsigned query only names a key.
type Login struct {
	Key    ssh.PublicKey
	Proven bool
}

type Action interface{ action() }

type (
	Resume  struct{}
	Wait    struct{}
	Prove   struct{}
	Connect struct{ PodIP netip.Addr }
	Refuse  struct{ Err error }
)

func (Resume) action()  {}
func (Wait) action()    {}
func (Prove) action()   {}
func (Connect) action() {}
func (Refuse) action()  {}

func Decide(o Observation, login Login) Action {
	switch {
	case !o.Exists:
		return Refuse{ErrNotFound}
	case !o.Labeled:
		return Refuse{ErrNotWorkspace}
	case o.Owner.Name == "":
		return Refuse{ErrNoOwner}
	case !o.Owner.Exists:
		return Refuse{ErrOwnerNotFound}
	case !owns(o.Owner.Keys, login.Key):
		return Refuse{ErrKeyNotAuthorized}
	case o.Expired:
		return Refuse{ErrExpired}
	case o.Mode == Suspended && !login.Proven:
		return Prove{}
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
	case Connect, Prove, Refuse:
		return true
	default:
		return false
	}
}

// ParseKeys parses authorized_keys lines and drops any that are malformed or
// carry options, so a bad line can never authorize a login.
func ParseKeys(lines []string) []ssh.PublicKey {
	var keys []ssh.PublicKey
	for _, line := range lines {
		key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || len(options) > 0 || len(bytes.TrimSpace(rest)) > 0 {
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

func owns(keys []ssh.PublicKey, key ssh.PublicKey) bool {
	want := key.Marshal()
	for _, k := range keys {
		if bytes.Equal(k.Marshal(), want) {
			return true
		}
	}
	return false
}
