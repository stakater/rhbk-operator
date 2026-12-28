package realm

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/stakater/rhbk-operator/internal/constants"
	"github.com/stakater/rhbk-operator/internal/resources"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	v1 "k8s.io/api/core/v1"
)

const BusyboxImage = "registry.access.redhat.com/ubi8/ubi:8.10-1088"
const ProvidersPATH = "/opt/keycloak/providers"

// ValidateProviders returns an error for the first provider without a sha256.
func ValidateProviders(cr *v1alpha1.Keycloak) error {
	for _, p := range cr.Spec.Providers {
		if p.SHA256 == "" {
			return fmt.Errorf("spec.providers[%s].sha256 is required", p.Name)
		}
	}

	return nil
}

func GetInitContainer(cr *v1alpha1.Keycloak) []v1.Container {
	if len(cr.Spec.Providers) == 0 {
		return nil
	}

	// Fail closed: any download or checksum failure must fail the init
	// container (issue #5 / SEC.2). PROVIDERS_DIR is overridable only so
	// tests can execute this script against a temp dir.
	script := "set -euo pipefail\n"
	script += fmt.Sprintf("PROVIDERS_DIR=\"${PROVIDERS_DIR:-%s}\"\n", ProvidersPATH)
	script += "mkdir -p \"$PROVIDERS_DIR\"\n"

	downloadContainer := v1.Container{
		Name:            "fetch",
		Image:           BusyboxImage,
		SecurityContext: resources.RestrictedContainerSecurityContext(),
		Env:             []v1.EnvVar{},
		Command: []string{
			"/bin/bash",
		},
		Args: []string{
			"-c",
		},
		VolumeMounts: []v1.VolumeMount{
			{
				Name:      "providers",
				MountPath: ProvidersPATH,
			},
			{
				Name:      constants.TrustedCaVolume,
				MountPath: constants.TrustedCaVolumeMountPath,
			},
		},
	}

	for _, p := range cr.Spec.Providers {
		envName := ConvertToEnvName(p.Name)
		if p.URL.Value != "" {
			downloadContainer.Env = append(downloadContainer.Env, v1.EnvVar{
				Name:  envName,
				Value: p.URL.Value,
			})
		} else {
			downloadContainer.Env = append(downloadContainer.Env, v1.EnvVar{
				Name: envName,
				ValueFrom: &v1.EnvVarSource{
					SecretKeyRef: p.URL.Secret,
				},
			})
		}

		script += fmt.Sprintf("curl -Lf --show-error --cacert %s/ca-bundle.crt -o \"$PROVIDERS_DIR/%s\" \"${%s}\"\n",
			constants.TrustedCaVolumeMountPath, p.Name, envName)
		script += fmt.Sprintf("echo \"%s  $PROVIDERS_DIR/%s\" | sha256sum -c -\n",
			strings.ToLower(p.SHA256), p.Name)
	}

	downloadContainer.Args = []string{
		"-c",
		script,
	}
	return []v1.Container{
		downloadContainer,
	}
}

func ConvertToEnvName(input string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9_]`)
	sanitized := re.ReplaceAllString(input, "_")

	if unicode.IsDigit(rune(sanitized[0])) {
		sanitized = "_" + sanitized
	}

	return strings.ToUpper(sanitized)
}
