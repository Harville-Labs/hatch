package control_test

import (
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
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
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true, RemoteControl: []string{"codex", "claude"}}})
	expectRemoteControl(t, sb, "claude,codex", "claude codex")

	plain := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	expectRemoteControl(t, plain, "", "")
}

func TestApplyTurnsRemoteControlOnChangesItAndTurnsItOff(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})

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
	w := c.View(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", RemoteControl: []string{"codex", "claude"}}}))
	if want := []string{"claude", "codex"}; !reflect.DeepEqual(w.RemoteControl, want) {
		t.Fatalf("View RemoteControl = %v, want %v", w.RemoteControl, want)
	}
	if plain := c.View(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})); plain.RemoteControl != nil {
		t.Fatalf("View RemoteControl = %v for a workspace without it, want none", plain.RemoteControl)
	}
}

func TestEveryWorkspaceGetsASignInTokenThatOutlivesUpdates(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	if got := control.SignInToken(c.Apply(sb, control.Update{Name: "dev", SignInToken: "t0"}, now)); got != "t0" {
		t.Fatalf("a workspace without Remote Control got sign-in token %q, want t0 for its task server", got)
	}

	on := c.Apply(sb, control.Update{Name: "dev", RemoteControl: []control.Harness{control.Codex}, SetRemoteControl: true, SignInToken: "t1"}, now)
	if got := control.SignInToken(on); got != "t1" {
		t.Fatalf("turning Remote Control on gave token %q, want t1", got)
	}
	resized := c.Apply(on, control.Update{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:v2", SignInToken: "t2"}, now)
	if got := control.SignInToken(resized); got != "t1" {
		t.Fatalf("a restart replaced the token with %q, want t1 kept", got)
	}

	before := on.DeepCopy()
	untouched := c.Apply(on, control.Update{Name: "dev", TTL: time.Hour, SetTTL: true}, now)
	if !reflect.DeepEqual(untouched.Spec.PodTemplate, before.Spec.PodTemplate) {
		t.Fatal("a ttl change rewrote the pod template")
	}

	legacy := on.DeepCopy()
	legacy.Spec.PodTemplate.Spec.Containers[0].Env = nil
	if got := control.SignInToken(c.Apply(legacy, control.Update{Name: "dev", Image: "x", SignInToken: "t3"}, now)); got != "t3" {
		t.Fatalf("a Remote Control workspace without a token got %q on restart, want t3", got)
	}

	if got := control.SignInToken(c.Apply(on, control.Update{Name: "dev", SetRemoteControl: true}, now)); got != "t1" {
		t.Fatalf("turning Remote Control off left token %q, want t1 kept for the task server", got)
	}
}
