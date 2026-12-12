package control

import (
	"slices"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

// The chart's template is the workspace with its own Docker daemon. These
// are the parts withoutDocker removes for a workspace created without one.
const (
	DockerContainer = "docker"
	dockerSocket    = "docker-socket"
	dockerData      = "docker"
)

// HasDocker reports whether sb runs a Docker daemon beside the workspace.
func HasDocker(sb *agentsv1beta1.Sandbox) bool {
	return slices.ContainsFunc(sb.Spec.PodTemplate.Spec.Containers, func(c corev1.Container) bool { return c.Name == DockerContainer })
}

func withoutDocker(sb *agentsv1beta1.Sandbox) {
	pod := &sb.Spec.PodTemplate.Spec
	pod.Containers = slices.DeleteFunc(pod.Containers, func(c corev1.Container) bool { return c.Name == DockerContainer })
	for i := range pod.Containers {
		pod.Containers[i].VolumeMounts = slices.DeleteFunc(pod.Containers[i].VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == dockerSocket })
	}
	pod.Volumes = slices.DeleteFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Name == dockerSocket })
	if pod.SecurityContext != nil {
		pod.SecurityContext.FSGroupChangePolicy = nil
	}
	sb.Spec.VolumeClaimTemplates = slices.DeleteFunc(sb.Spec.VolumeClaimTemplates, func(v agentsv1beta1.PersistentVolumeClaimTemplate) bool { return v.Name == dockerData })
}
