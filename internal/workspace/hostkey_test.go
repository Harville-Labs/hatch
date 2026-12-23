package workspace_test

import (
	"errors"
	"testing"

	"github.com/Harville-Labs/hatch/internal/hatchtest"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestCheckHostKey(t *testing.T) {
	key := hatchtest.PublicKey(t)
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
		{"a different key is refused", workspace.HostKeyPin{Pinned: true, Line: workspace.HostKeyLine(hatchtest.PublicKey(t))}, false, workspace.ErrHostKeyChanged},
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
