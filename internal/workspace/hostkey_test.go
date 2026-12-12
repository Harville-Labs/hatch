package workspace_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

func newHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestCheckHostKey(t *testing.T) {
	key := newHostKey(t)
	line := workspace.HostKeyLine(key)
	tests := []struct {
		name      string
		pin       workspace.HostKeyPin
		wantLearn bool
		wantErr   error
	}{
		{"no pin learns the presented key", workspace.HostKeyPin{}, true, nil},
		{"the pinned key is trusted", workspace.HostKeyPin{Pinned: true, Line: line}, false, nil},
		{"the pinned key with a comment is trusted", workspace.HostKeyPin{Pinned: true, Line: line + " hatch-workspace"}, false, nil},
		{"a different key is refused", workspace.HostKeyPin{Pinned: true, Line: workspace.HostKeyLine(newHostKey(t))}, false, workspace.ErrHostKeyChanged},
		{"an empty pin is refused, not relearned", workspace.HostKeyPin{Pinned: true}, false, workspace.ErrHostKeyUnreadable},
		{"a malformed pin is refused", workspace.HostKeyPin{Pinned: true, Line: "not a key"}, false, workspace.ErrHostKeyUnreadable},
		{"a pin with options is refused", workspace.HostKeyPin{Pinned: true, Line: "restrict " + line}, false, workspace.ErrHostKeyUnreadable},
		{"a pin of two keys is refused", workspace.HostKeyPin{Pinned: true, Line: line + "\n" + line}, false, workspace.ErrHostKeyUnreadable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			learn, err := workspace.CheckHostKey(tt.pin, key)
			if learn != tt.wantLearn || !errors.Is(err, tt.wantErr) {
				t.Fatalf("CheckHostKey = %v, %v; want %v, %v", learn, err, tt.wantLearn, tt.wantErr)
			}
		})
	}
}
