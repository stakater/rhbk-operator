/*
Copyright 2024.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// KeycloakSpec defines the desired state of Keycloak
type KeycloakSpec struct {
	// +optional
	// Keycloak version to install; default is 26.0-6.
	// Takes a tag (26.0-6), tag@sha256:<digest>, or bare sha256:<digest>.
	//+kubebuilder:default:="26.0-6"
	// +kubebuilder:validation:Pattern=`^(sha256:[a-f0-9]{64}|[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}(@sha256:[a-f0-9]{64})?)$`
	Version string `json:"version,omitempty"`

	// +optional
	// Verbose passes --verbose to kc.sh in the instance and in its new realm
	// import jobs: full error details (stack traces) when a kc.sh command fails.
	// It does not change the log level; set KC_LOG_LEVEL in additionalOptions
	// for that. A failed import job stays as it is: delete it to run the import
	// again with this setting.
	Verbose bool `json:"verbose,omitempty"`

	// +required
	// PostgreSQL Database configurations
	Database *PostgresDatabase `json:"database"`

	// +optional
	// Extra options to load, or override existing ENVs
	AdditionalOptions []SecretOptionVar `json:"additionalOptions,omitempty"`

	// +required
	// Number of instances
	// +kubebuilder:validation:Minimum=1
	Instances *int32 `json:"instances"`

	// +optional
	// Trusted CA bundle from configmap
	TrustedCABundles *v1.LocalObjectReference `json:"trustedCABundles,omitempty"`

	// +optional
	// Admin credentials
	Admin AdminUser `json:"admin,omitempty"`

	// +optional
	// Custom providers & SPIs to add to the RHBK installation
	Providers []Provider `json:"providers,omitempty"`

	// Configurations for hostname related options
	// Default proxy is false
	NetworkConfig *NetworkConfig `json:"networkOptions,omitempty"`

	// +optional
	// Realm sizing
	Sizing *RealmSizing `json:"sizing,omitempty"`

	// +optional
	// Policy for which namespaces may import realms into this instance via
	// KeycloakImport. Imports from the instance's own namespace are always
	// allowed. When unset, only same-namespace imports are allowed.
	RealmImportPolicy *RealmImportPolicy `json:"realmImportPolicy,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=mountPath
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:XValidation:rule="self.all(a, self.all(b, !b.mountPath.startsWith(a.mountPath + '/')))",message="a mountPath must not be under another mountPath: each entry is a file"
	// Secret keys mounted as read-only files in the Keycloak container (and
	// the realm import Job), e.g. a Kerberos keytab. Any change here rolls the
	// running pods. A pod starts only when its Secrets and keys exist; a changed
	// Secret reaches a pod only after a restart. After a wrong name or key is
	// corrected, delete the stuck pod: it is not replaced. A realm import Job
	// whose pod waits is rebuilt when the instance is ready again. One whose
	// pod already ended (an evicted or deleted pod counts) is not: delete it.
	SecretMounts []SecretMount `json:"secretMounts,omitempty"`
}

// SecretMount mounts one Secret key as a file at mountPath.
type SecretMount struct {
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^(/([^/.][^/]*|\.[^/.][^/]*|\.\.[^/]+))+$`
	// +kubebuilder:validation:XValidation:rule="!['/mnt/certificates', '/opt/keycloak/providers', '/conf/truststores', '/mnt/realm-import', '/var/run/secrets/kubernetes.io/serviceaccount', '/run/secrets/kubernetes.io/serviceaccount'].exists(p, self == p || self.startsWith(p + '/') || p.startsWith(self + '/'))",message="mountPath must not be at, under or above a reserved mount: /mnt/certificates, /opt/keycloak/providers, /conf/truststores, /mnt/realm-import, /var/run/secrets/kubernetes.io/serviceaccount (also through /run)"
	// Absolute, normalized path of the file, e.g. /etc/krb5.keytab. It must not
	// be a directory in the image, such as /etc: the container would not start.
	// The reserved-mount rule guards against mistakes; it is not a security
	// control.
	MountPath string `json:"mountPath"`

	Secret SecretKeyRef `json:"secret"`
}

// Not v1.SecretKeySelector: its optional flag breaks subPath mounts, and it
// accepts an empty name or a "../" key that the Pod API rejects only later.

// SecretKeyRef names a key of a Secret in the Keycloak CR's namespace.
type SecretKeyRef struct {
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	Name string `json:"name"`

	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^\.?[-_a-zA-Z0-9][-._a-zA-Z0-9]*$`
	Key string `json:"key"`
}

// RealmImportPolicy declares which source namespaces a Keycloak instance
// accepts KeycloakImport resources from. It is the instance owner's opt-in:
// only someone who can edit the target Keycloak CR can widen it.
type RealmImportPolicy struct {
	// +optional
	// Namespaces allowed to import realms into this instance. "*" allows all
	// namespaces.
	AllowedNamespaces []string `json:"allowedNamespaces,omitempty"`
}

type NetworkConfig struct {
	// Enable proxy mode will set
	// KC_PROXY_HEADERS=xforwarded
	// PROXY is expected to block paths according to https://www.keycloak.org/server/reverseproxy
	Proxy bool `json:"proxy,omitempty"`

	// Required if Proxy is disabled
	Hostname string `json:"hostname,omitempty"`
}

type Provider struct {
	// File name of the JAR in the providers directory.
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9._+-]*$`
	Name string `json:"name"`
	// +kubebuilder:validation:XValidation:rule="has(self.secret) || (has(self.value) && size(self.value) > 0)",message="url needs a value or a secret reference"
	URL SecretOption `json:"url"`

	// SHA256 is the hex digest of the provider JAR; the download init container
	// verifies it and fails closed on mismatch. The operator requires it: while
	// it is missing, the operator does not create or change the StatefulSet.
	// The schema does not require it yet, because OLM refuses an upgrade when an
	// existing CR misses a required field, and the previous CRD drops the field.
	// +optional
	// +kubebuilder:validation:Pattern=`^[a-fA-F0-9]{64}$`
	SHA256 string `json:"sha256,omitempty"`
}

type AdminUser struct {
	Username SecretOption `json:"username,omitempty"`
	// +kubebuilder:validation:XValidation:rule="!has(self.value)",message="credentials must be a secret reference (secret:), not an inline value"
	Password SecretOption `json:"password,omitempty"`
}

type Features struct {
	Enabled  []string `json:"enabled,omitempty"`
	Disabled []string `json:"disabled,omitempty"`
}

type PostgresDatabase struct {
	// +kubebuilder:validation:XValidation:rule="has(self.secret) || (has(self.value) && size(self.value) > 0)",message="host needs a value or a secret reference"
	Host SecretOption `json:"host"`
	// +kubebuilder:validation:XValidation:rule="has(self.secret) || (has(self.value) && size(self.value) > 0)",message="port needs a value or a secret reference"
	Port SecretOption `json:"port"`
	// +kubebuilder:validation:XValidation:rule="has(self.secret) || (has(self.value) && size(self.value) > 0)",message="user needs a value or a secret reference"
	User SecretOption `json:"user"`
	// +kubebuilder:validation:XValidation:rule="!has(self.value)",message="credentials must be a secret reference (secret:), not an inline value"
	// +kubebuilder:validation:XValidation:rule="has(self.secret)",message="database password must reference a secret"
	Password SecretOption `json:"password"`
}

// +kubebuilder:validation:XValidation:rule="!(has(self.value) && has(self.secret))",message="set value or secret, not both"
// +kubebuilder:validation:XValidation:rule="has(self.value) || has(self.secret)",message="a substitution needs a value or a secret reference"
type SecretOptionVar struct {
	Name string `json:"name"`
	// A pointer, so that an explicit empty value survives the operator's own
	// updates of the CR; without it, the value-or-secret rule rejects them.
	Value  *string               `json:"value,omitempty"`
	Secret *v1.SecretKeySelector `json:"secret,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!(has(self.value) && has(self.secret))",message="set value or secret, not both"
type SecretOption struct {
	Value  string                `json:"value,omitempty"`
	Secret *v1.SecretKeySelector `json:"secret,omitempty"`
}

// KeycloakStatus defines the observed state of Keycloak
type KeycloakStatus struct {
	Conditions `json:",inline"`
}

// AllowsImportFrom reports whether a KeycloakImport in sourceNamespace may
// import realms into this instance. Same-namespace imports are always
// allowed; cross-namespace imports require the instance to list the source
// namespace (or "*") in spec.realmImportPolicy.allowedNamespaces.
func (kc *Keycloak) AllowsImportFrom(sourceNamespace string) bool {
	if sourceNamespace == kc.Namespace {
		return true
	}

	if kc.Spec.RealmImportPolicy == nil {
		return false
	}

	for _, ns := range kc.Spec.RealmImportPolicy.AllowedNamespaces {
		if ns == "*" || ns == sourceNamespace {
			return true
		}
	}

	return false
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status

// Keycloak is the Schema for the keycloaks API
type Keycloak struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   KeycloakSpec   `json:"spec,omitempty"`
	Status KeycloakStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// KeycloakList contains a list of Keycloak
type KeycloakList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Keycloak `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Keycloak{}, &KeycloakList{})
}
