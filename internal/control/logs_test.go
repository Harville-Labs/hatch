package control_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

func TestLogSourcesAreTheContainersOfTheWorkspacesOwnPod(t *testing.T) {
	c := newConfig(t)
	plain := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	if got := control.LogSources(plain); !reflect.DeepEqual(got, []string{control.Container}) {
		t.Errorf("a plain workspace's sources = %v, want only the workspace container", got)
	}
	desk := create(t, c, control.CreateInput{Name: "desk", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Desktop: true, Docker: true}})
	got := control.LogSources(desk)
	for _, want := range []string{control.Container, control.Docker.Container, control.Desktop.Container} {
		if !slices.Contains(got, want) {
			t.Errorf("sources %v miss %s", got, want)
		}
	}
	if slices.Contains(got, control.LoginJobContainer) {
		t.Errorf("sources %v name the login Job's container, whose pod isn't the workspace's", got)
	}
}

func TestParseLogs(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true}})
	tests := []struct {
		name string
		in   control.LogsInput
		want control.Logs
		err  bool
	}{
		{"the workspace container by default", control.LogsInput{Name: "dev"}, control.Logs{Container: control.Container, Lines: control.DefaultLogLines}, false},
		{"a sidecar the workspace runs", control.LogsInput{Name: "dev", Container: "docker", Lines: 20}, control.Logs{Container: "docker", Lines: 20}, false},
		{"lines capped", control.LogsInput{Name: "dev", Lines: 1 << 20}, control.Logs{Container: control.Container, Lines: control.MaxLogLines}, false},
		{"a sidecar it doesn't run", control.LogsInput{Name: "dev", Container: "desktop"}, control.Logs{}, true},
		{"negative lines", control.LogsInput{Name: "dev", Lines: -1}, control.Logs{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := control.ParseLogs(sb, tt.in)
			if (err != nil) != tt.err || got != tt.want {
				t.Fatalf("ParseLogs = %+v, %v; want %+v, error %v", got, err, tt.want, tt.err)
			}
			if tt.in.Container == "desktop" && !errors.Is(err, control.ErrUnknownLogSource) {
				t.Fatalf("err = %v, want ErrUnknownLogSource", err)
			}
		})
	}
	if opts := (control.Logs{Container: "docker", Lines: 20}).LogOptions(); *opts.LimitBytes != control.MaxLogBytes || *opts.TailLines != 20 || opts.Follow {
		t.Errorf("LogOptions = %+v, want 20 lines, at most %d bytes, no follow", opts, control.MaxLogBytes)
	}
}
