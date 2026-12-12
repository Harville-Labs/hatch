package control_test

import (
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func remoteControlEnv(t *testing.T, sb *agentsv1beta1.Sandbox) []corev1.EnvVar {
	t.Helper()
	var found []corev1.EnvVar
	for _, e := range workspaceContainer(t, sb).Env {
		if e.Name == control.RemoteControlEnv {
			found = append(found, e)
		}
	}
	return found
}

func expectRemoteControl(t *testing.T, sb *agentsv1beta1.Sandbox, annotation, env string) {
	t.Helper()
	got, ok := sb.Annotations[workspace.RemoteControlAnnotation]
	if annotation == "" && ok || got != annotation {
		t.Errorf("annotation %s = %q (set %v), want %q", workspace.RemoteControlAnnotation, got, ok, annotation)
	}
	vars := remoteControlEnv(t, sb)
	switch {
	case env == "" && len(vars) != 0:
		t.Errorf("%s = %v, want it unset", control.RemoteControlEnv, vars)
	case env != "" && (len(vars) != 1 || vars[0].Value != env):
		t.Errorf("%s = %v, want one variable %q", control.RemoteControlEnv, vars, env)
	}
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		if ct.Name == control.Container {
			continue
		}
		for _, e := range ct.Env {
			if e.Name == control.RemoteControlEnv {
				t.Errorf("container %s has %s; only the workspace container runs Remote Control", ct.Name, control.RemoteControlEnv)
			}
		}
	}
}

func TestRenderRecordsRemoteControlInTheAnnotationAndTheWorkspaceEnvironment(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true, RemoteControl: []string{"codex", "claude"}})
	expectRemoteControl(t, sb, "claude,codex", "claude codex")

	plain := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest"})
	expectRemoteControl(t, plain, "", "")
}

func TestApplyTurnsRemoteControlOnChangesItAndTurnsItOff(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest"})

	on := c.Apply(sb, control.Update{Name: "dev", RemoteControl: []control.Harness{control.Codex}, SetRemoteControl: true}, now)
	expectRemoteControl(t, on, "codex", "codex")
	expectRemoteControl(t, sb, "", "")

	both := c.Apply(on, control.Update{Name: "dev", RemoteControl: []control.Harness{control.Claude, control.Codex}, SetRemoteControl: true}, now)
	expectRemoteControl(t, both, "claude,codex", "claude codex")

	kept := c.Apply(both, control.Update{Name: "dev", TTL: time.Hour, SetTTL: true}, now)
	expectRemoteControl(t, kept, "claude,codex", "claude codex")

	kept.Annotations[idle.RemoteControlStatusAnnotation] = "claude=connected"
	off := c.Apply(kept, control.Update{Name: "dev", SetRemoteControl: true}, now)
	expectRemoteControl(t, off, "", "")
	if status, ok := off.Annotations[idle.RemoteControlStatusAnnotation]; ok {
		t.Fatalf("turning Remote Control off kept its status %q", status)
	}
}

func TestViewReportsTheRemoteControlHarnesses(t *testing.T) {
	c := newConfig(t)
	w := c.View(create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest", RemoteControl: []string{"codex", "claude"}}))
	if want := []string{"claude", "codex"}; !reflect.DeepEqual(w.RemoteControl, want) {
		t.Fatalf("View RemoteControl = %v, want %v", w.RemoteControl, want)
	}
	if plain := c.View(create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest"})); plain.RemoteControl != nil {
		t.Fatalf("View RemoteControl = %v for a workspace without it, want none", plain.RemoteControl)
	}
}
