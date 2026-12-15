package control

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// A Harness is an agent CLI whose Remote Control the workspace image can run.
type Harness string

const (
	Claude      Harness = "claude"
	Codex       Harness = "codex"
	T3          Harness = "t3"
	OpenCode    Harness = "opencode"
	Antigravity Harness = "antigravity"

	RemoteControlEnv    = "HATCH_REMOTE_CONTROL"
	remoteControlJoiner = ","
)

var (
	harnesses         = []Harness{Claude, Codex, T3, OpenCode, Antigravity}
	ErrUnknownHarness = errors.New("unknown remoteControl harness")
)

func parseRemoteControl(names []string) ([]Harness, error) {
	for _, name := range names {
		if !slices.Contains(harnesses, Harness(name)) {
			return nil, fmt.Errorf("%q: %w (harnesses: %s)", name, ErrUnknownHarness, joinHarnesses(harnesses, ", "))
		}
	}
	var parsed []Harness
	for _, h := range harnesses {
		if slices.Contains(names, string(h)) {
			parsed = append(parsed, h)
		}
	}
	return parsed, nil
}

// Shareable reports whether h's login may serve all of a User's workspaces at
// once, which holds only for a harness in SharedLogins.
func (h Harness) Shareable() bool {
	return slices.ContainsFunc(SharedLogins, func(l Login) bool { return l.Name == string(h) })
}

func joinHarnesses(hs []Harness, sep string) string {
	return strings.Join(harnessNames(hs), sep)
}

func harnessNames(hs []Harness) []string {
	names := make([]string, len(hs))
	for i, h := range hs {
		names[i] = string(h)
	}
	return names
}

func withRemoteControl(sb *agentsv1beta1.Sandbox, hs []Harness) {
	delete(sb.Annotations, workspace.RemoteControlAnnotation)
	delete(sb.Annotations, idle.RemoteControlStatusAnnotation)
	if len(hs) > 0 {
		if sb.Annotations == nil {
			sb.Annotations = map[string]string{}
		}
		sb.Annotations[workspace.RemoteControlAnnotation] = joinHarnesses(hs, remoteControlJoiner)
	}
	for i := range sb.Spec.PodTemplate.Spec.Containers {
		ct := &sb.Spec.PodTemplate.Spec.Containers[i]
		if ct.Name != Container {
			continue
		}
		ct.Env = slices.DeleteFunc(ct.Env, func(e corev1.EnvVar) bool { return e.Name == RemoteControlEnv })
		if len(hs) > 0 {
			ct.Env = append(ct.Env, corev1.EnvVar{Name: RemoteControlEnv, Value: joinHarnesses(hs, " ")})
		}
	}
}

// RemoteControlOf lists the harnesses whose Remote Control sb runs.
func RemoteControlOf(sb *agentsv1beta1.Sandbox) []string {
	value := sb.Annotations[workspace.RemoteControlAnnotation]
	if value == "" {
		return nil
	}
	return strings.Split(value, remoteControlJoiner)
}

// withSignIn gives the workspace container of a workspace with Remote Control
// the token its sign-in server takes, keeping one it has, and takes it from
// a workspace without. The token is set only when given, so an update that
// doesn't restart the workspace leaves its pod template alone.
func withSignIn(sb *agentsv1beta1.Sandbox, token string) {
	on := len(RemoteControlOf(sb)) > 0
	for i := range sb.Spec.PodTemplate.Spec.Containers {
		ct := &sb.Spec.PodTemplate.Spec.Containers[i]
		if ct.Name != Container {
			continue
		}
		has := slices.ContainsFunc(ct.Env, func(e corev1.EnvVar) bool { return e.Name == login.SignInTokenEnv })
		switch {
		case !on:
			ct.Env = slices.DeleteFunc(ct.Env, func(e corev1.EnvVar) bool { return e.Name == login.SignInTokenEnv })
		case !has && token != "":
			ct.Env = append(ct.Env, corev1.EnvVar{Name: login.SignInTokenEnv, Value: token})
		}
	}
}

// SignInToken is the token of sb's sign-in server, or "" when it has none.
func SignInToken(sb *agentsv1beta1.Sandbox) string {
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		if ct.Name != Container {
			continue
		}
		for _, e := range ct.Env {
			if e.Name == login.SignInTokenEnv {
				return e.Value
			}
		}
	}
	return ""
}
