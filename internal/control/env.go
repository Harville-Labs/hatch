package control

import (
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
