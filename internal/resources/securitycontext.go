package resources

import (
	corev1 "k8s.io/api/core/v1"
)

// RestrictedPodSecurityContext returns the pod-level securityContext for the
// restricted-v2/PSA-restricted profile. runAsUser and fsGroup are deliberately
// not set: OpenShift assigns them from the namespace's UID range, and a
// hardcoded UID would violate the restricted SCC instead of satisfying it.
func RestrictedPodSecurityContext() *corev1.PodSecurityContext {
	return &corev1.PodSecurityContext{
		RunAsNonRoot: ptr(true),
		SeccompProfile: &corev1.SeccompProfile{
			Type: corev1.SeccompProfileTypeRuntimeDefault,
		},
	}
}

// RestrictedContainerSecurityContext returns the container-level
// securityContext for the restricted-v2/PSA-restricted profile.
func RestrictedContainerSecurityContext() *corev1.SecurityContext {
	return &corev1.SecurityContext{
		AllowPrivilegeEscalation: ptr(false),
		RunAsNonRoot:             ptr(true),
		Capabilities: &corev1.Capabilities{
			Drop: []corev1.Capability{"ALL"},
		},
		SeccompProfile: &corev1.SeccompProfile{
			Type: corev1.SeccompProfileTypeRuntimeDefault,
		},
	}
}

func ptr[T any](v T) *T {
	return &v
}
