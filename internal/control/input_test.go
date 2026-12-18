package control_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestParseCreate(t *testing.T) {
	c := newConfig(t)
	valid := control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}}
	with := func(edit func(*control.CreateInput)) control.CreateInput {
		in := valid
		edit(&in)
		return in
	}
	tests := []struct {
		name string
		in   control.CreateInput
		want error
	}{
		{"defaults fill size and disk", valid, nil},
		{"any tag of an allowed repository", with(func(in *control.CreateInput) { in.Image = "ghcr.io/harville-labs/hatch/workspace:sha-abc" }), nil},
		{"a digest of an allowed repository", with(func(in *control.CreateInput) {
			in.Image = "ghcr.io/harville-labs/hatch/workspace@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		}), nil},
		{"an exactly listed image", with(func(in *control.CreateInput) { in.Image = "docker.io/library/debian:13" }), nil},
		{"another tag of an exactly listed image", with(func(in *control.CreateInput) { in.Image = "docker.io/library/debian:12" }), control.ErrImageNotAllowed},
		{"a repository that only shares a prefix", with(func(in *control.CreateInput) { in.Image = "ghcr.io/harville-labs/hatch/workspace-evil:latest" }), control.ErrImageNotAllowed},
		{"a path below an allowed repository", with(func(in *control.CreateInput) { in.Image = "ghcr.io/harville-labs/hatch/workspace:x/y" }), control.ErrImageNotAllowed},
		{"an allowed repository without a tag", with(func(in *control.CreateInput) { in.Image = "ghcr.io/harville-labs/hatch/workspace" }), nil},
		{"the reserved name", with(func(in *control.CreateInput) { in.Name = "hatch" }), control.ErrReserved},
		{"a name that is no DNS label", with(func(in *control.CreateInput) { in.Name = "Dev" }), workspace.ErrInvalidName},
		{"an unknown size", with(func(in *control.CreateInput) { in.Size = "huge" }), control.ErrUnknownSize},
		{"a malformed ttl", with(func(in *control.CreateInput) { in.TTL = "tomorrow" }), control.ErrInvalidTTL},
		{"a negative ttl", with(func(in *control.CreateInput) { in.TTL = "-1h" }), control.ErrInvalidTTL},
		{"a zero disk", with(func(in *control.CreateInput) { in.Disk = "0" }), control.ErrInvalidDisk},
		{"a malformed disk", with(func(in *control.CreateInput) { in.Disk = "lots" }), control.ErrInvalidDisk},
		{"an unknown remote control harness", with(func(in *control.CreateInput) { in.RemoteControl = []string{"claude", "Claude"} }), control.ErrUnknownHarness},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.ParseCreate("ada", tt.in)
			if !errors.Is(err, tt.want) {
				t.Fatalf("ParseCreate error = %v, want %v", err, tt.want)
			}
		})
	}

	got, err := c.ParseCreate("ada", with(func(in *control.CreateInput) { in.Size = "large"; in.Disk = "20Gi"; in.TTL = "8h" }))
	if err != nil {
		t.Fatal(err)
	}
	if got.Size.Limits.CPU.String() != "4" || got.Disk.String() != "20Gi" || got.TTL != 8*time.Hour {
		t.Fatalf("ParseCreate = %+v, want size large, disk 20Gi, ttl 8h", got)
	}
	got, err = c.ParseCreate("ada", valid)
	if err != nil {
		t.Fatal(err)
	}
	if got.Size.Limits.CPU.String() != "1" || got.Disk.String() != "10Gi" || got.TTL != 0 {
		t.Fatalf("ParseCreate defaults = %+v, want size small, disk 10Gi and no ttl", got)
	}
}

func TestParseCreateListsEachRemoteControlHarnessOnceInAStableOrder(t *testing.T) {
	c := newConfig(t)
	got, err := c.ParseCreate("ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", RemoteControl: []string{"codex", "claude", "codex"}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []control.Harness{control.Claude, control.Codex}; !reflect.DeepEqual(got.RemoteControl, want) {
		t.Fatalf("RemoteControl = %v, want %v", got.RemoteControl, want)
	}
	_, err = c.ParseCreate("ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", RemoteControl: []string{"gemini"}}})
	if !errors.Is(err, control.ErrUnknownHarness) || !strings.Contains(err.Error(), "claude, codex") {
		t.Fatalf("ParseCreate with gemini error = %v, want ErrUnknownHarness naming claude and codex", err)
	}
}

func TestParseUpdateChangesOnlyTheGivenFields(t *testing.T) {
	c := newConfig(t)
	tests := []struct {
		name string
		in   control.UpdateInput
		want control.Update
		err  error
	}{
		{"nothing", control.UpdateInput{Name: "dev"}, control.Update{Name: "dev"}, nil},
		{"ttl 0 removes the expiry", control.UpdateInput{Name: "dev", TTL: "0"}, control.Update{Name: "dev", SetTTL: true}, nil},
		{"ttl", control.UpdateInput{Name: "dev", TTL: "2h"}, control.Update{Name: "dev", TTL: 2 * time.Hour, SetTTL: true}, nil},
		{"image outside the list", control.UpdateInput{Name: "dev", Image: "evil:latest"}, control.Update{}, control.ErrImageNotAllowed},
		{"unknown size", control.UpdateInput{Name: "dev", Size: "huge"}, control.Update{}, control.ErrUnknownSize},
		{"remote control", control.UpdateInput{Name: "dev", RemoteControl: &[]string{"codex", "claude", "codex"}},
			control.Update{Name: "dev", RemoteControl: []control.Harness{control.Claude, control.Codex}, SetRemoteControl: true}, nil},
		{"an empty remote control list turns it off", control.UpdateInput{Name: "dev", RemoteControl: &[]string{}},
			control.Update{Name: "dev", SetRemoteControl: true}, nil},
		{"an unknown remote control harness", control.UpdateInput{Name: "dev", RemoteControl: &[]string{"gemini"}}, control.Update{}, control.ErrUnknownHarness},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.ParseUpdate("ada", tt.in)
			if !errors.Is(err, tt.err) {
				t.Fatalf("ParseUpdate error = %v, want %v", err, tt.err)
			}
			if err == nil && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParseUpdate = %+v, want %+v", got, tt.want)
			}
		})
	}
	got, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Size: "large"})
	if err != nil || got.Size == nil || got.Size.Limits.Memory.String() != "8Gi" {
		t.Fatalf("ParseUpdate size = %+v, %v; want the large size", got, err)
	}
}

func TestParseRequestDefaultsTheTTL(t *testing.T) {
	c := newConfig(t)
	got, err := c.ParseRequest(control.RequestInput{Pool: "fast"})
	if err != nil || got.TTL != time.Hour || got.Pool != "fast" {
		t.Fatalf("ParseRequest = %+v, %v; want pool fast with the 1h default", got, err)
	}
	if _, err := c.ParseRequest(control.RequestInput{Pool: "fast", TTL: "0"}); !errors.Is(err, control.ErrInvalidTTL) {
		t.Fatalf("ParseRequest with ttl 0 error = %v, want ErrInvalidTTL", err)
	}
	if got, err := c.ParseRequest(control.RequestInput{Pool: "fast", TTL: "24h"}); err != nil || got.TTL != 24*time.Hour {
		t.Fatalf("ParseRequest with ttl 24h = %+v, %v; want the 24h maximum accepted", got, err)
	}
	if _, err := c.ParseRequest(control.RequestInput{Pool: "fast", TTL: "87600h"}); !errors.Is(err, control.ErrTTLTooLong) {
		t.Fatalf("ParseRequest with ttl 87600h error = %v, want ErrTTLTooLong", err)
	}
	if _, err := c.ParseRequest(control.RequestInput{Pool: "Fast"}); !errors.Is(err, workspace.ErrInvalidName) {
		t.Fatalf("ParseRequest with an invalid pool error = %v, want ErrInvalidName", err)
	}
}

func TestParseDeleteNeedsTheNameAsConfirmation(t *testing.T) {
	tests := []struct {
		in   control.DeleteInput
		want error
	}{
		{control.DeleteInput{Name: "dev", Confirm: "dev"}, nil},
		{control.DeleteInput{Name: "dev"}, control.ErrNotConfirmed},
		{control.DeleteInput{Name: "dev", Confirm: "yes"}, control.ErrNotConfirmed},
		{control.DeleteInput{Name: "dev", Confirm: "DEV"}, control.ErrNotConfirmed},
	}
	for _, tt := range tests {
		if _, err := control.ParseDelete(tt.in); !errors.Is(err, tt.want) {
			t.Errorf("ParseDelete(%+v) error = %v, want %v", tt.in, err, tt.want)
		}
	}
}
