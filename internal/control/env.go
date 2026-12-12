package control

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// A workspace mounts its owner's environment Secret at EnvDir, one file per
// key, and every SSH session exports those keys as variables. The Sandbox
// names the Secret only; the values stay in it.
const (
	EnvVolume       = "env"
	EnvDir          = "/etc/hatch/env"
	EnvSecretPrefix = "hatch-env-"
)

// EnvSecret is the Secret whose keys become owner's environment variables in
// every workspace owner has. An administrator creates it; it may be missing.
func EnvSecret(owner workspace.Name) string {
	return EnvSecretPrefix + string(owner)
}

func withEnv(sb *agentsv1beta1.Sandbox, owner workspace.Name) {
	pod := &sb.Spec.PodTemplate.Spec
	optional := true
	mode := int32(0o440)
	pod.Volumes = append(pod.Volumes, corev1.Volume{Name: EnvVolume, VolumeSource: corev1.VolumeSource{
		Secret: &corev1.SecretVolumeSource{SecretName: EnvSecret(owner), Optional: &optional, DefaultMode: &mode},
	}})
	for i := range pod.Containers {
		if pod.Containers[i].Name == Container {
			pod.Containers[i].VolumeMounts = append(pod.Containers[i].VolumeMounts,
				corev1.VolumeMount{Name: EnvVolume, MountPath: EnvDir, ReadOnly: true})
		}
	}
}

const (
	MaxEnvName  = 253
	MaxEnvValue = 64 << 10
)

var (
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	// reservedEnv are names hatch, sshd or the shell set in every session,
	// which a variable from the Secret would replace or break.
	reservedEnv = []string{
		"PATH", "LANG", "HOME", "USER", "LOGNAME", "SHELL", "PWD", "OLDPWD", "TERM", "MAIL",
		"DISPLAY", "DOCKER_HOST", "IFS", "ENV", "BASH_ENV", "SHLVL", "_",
	}
	reservedEnvPrefixes = []string{"SSH_", "HATCH_", "hatch_"}

	ErrEnvName     = fmt.Errorf("a variable name must start with a letter or _, hold only letters, digits and _, and be at most %d characters", MaxEnvName)
	ErrEnvReserved = fmt.Errorf("hatch, sshd or the shell sets this variable in every session; pick another name (reserved: %s, and names starting %s)", strings.Join(reservedEnv, " "), strings.Join(reservedEnvPrefixes, " "))
	ErrEnvValue    = fmt.Errorf("a value must be at most %d bytes with no NUL byte", MaxEnvValue)
)

// ParseEnvName checks the name of a variable in the owner's environment
// Secret. Any such name may be removed; ParseEnvSet says which may be set.
func ParseEnvName(name string) (string, error) {
	if len(name) > MaxEnvName || !envName.MatchString(name) {
		return "", fmt.Errorf("%q: %w", name, ErrEnvName)
	}
	return name, nil
}

// ParseEnvSet checks a variable to set in the owner's environment Secret.
func ParseEnvSet(name, value string) (string, error) {
	name, err := ParseEnvName(name)
	if err != nil {
		return "", err
	}
	if slices.Contains(reservedEnv, name) || slices.ContainsFunc(reservedEnvPrefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
		return "", fmt.Errorf("%s: %w", name, ErrEnvReserved)
	}
	if len(value) > MaxEnvValue || strings.ContainsRune(value, 0) {
		return "", fmt.Errorf("%s: %w", name, ErrEnvValue)
	}
	return name, nil
}
