package control

import (
	"slices"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

// A Sidecar is an optional container of the chart's template, with the pod
// volumes and volume claims only it uses. A workspace created without it
// loses all three.
type Sidecar struct {
	Container string
	volumes   []string
	claims    []string
	// fsGroupChangePolicy is the pod's, set for this sidecar's volume claims.
	fsGroupChangePolicy bool
}

var (
	// Docker runs a Docker daemon of the workspace's own on a socket in a pod-local emptyDir.
	Docker = Sidecar{Container: "docker", volumes: []string{"docker-socket"}, claims: []string{"docker"}, fsGroupChangePolicy: true}
	// Desktop runs an X display whose socket the workspace container shares.
	Desktop  = Sidecar{Container: "desktop", volumes: []string{"x11"}}
	sidecars = []Sidecar{Docker, Desktop}
)

// In reports whether sb runs the sidecar.
func (s Sidecar) In(sb *agentsv1beta1.Sandbox) bool {
	return slices.ContainsFunc(sb.Spec.PodTemplate.Spec.Containers, func(c corev1.Container) bool { return c.Name == s.Container })
}

func (s Sidecar) removeFrom(sb *agentsv1beta1.Sandbox) {
	pod := &sb.Spec.PodTemplate.Spec
	pod.Containers = slices.DeleteFunc(pod.Containers, func(c corev1.Container) bool { return c.Name == s.Container })
	for i := range pod.Containers {
		pod.Containers[i].VolumeMounts = slices.DeleteFunc(pod.Containers[i].VolumeMounts, func(m corev1.VolumeMount) bool { return slices.Contains(s.volumes, m.Name) })
	}
	pod.Volumes = slices.DeleteFunc(pod.Volumes, func(v corev1.Volume) bool { return slices.Contains(s.volumes, v.Name) })
	if s.fsGroupChangePolicy && pod.SecurityContext != nil {
		pod.SecurityContext.FSGroupChangePolicy = nil
	}
	sb.Spec.VolumeClaimTemplates = slices.DeleteFunc(sb.Spec.VolumeClaimTemplates, func(v agentsv1beta1.PersistentVolumeClaimTemplate) bool { return slices.Contains(s.claims, v.Name) })
}
