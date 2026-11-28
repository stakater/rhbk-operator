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
	// +kubebuilder:validation:Pattern=`^(sha256:[a-fA-F0-9]{64}|[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}(@sha256:[a-fA-F0-9]{64})?)$`
	Version string `json:"version,omitempty"`

	// +optional
	// Verbose opts the instance (and its realm import jobs) into Keycloak's
	// --verbose debug logging; off by default for production hygiene.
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
	Name string       `json:"name"`
	URL  SecretOption `json:"url"`

	// SHA256 is the required hex digest of the provider JAR; the download
	// init container verifies it and fails closed on mismatch.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Pattern=`^[a-fA-F0-9]{64}$`
	SHA256 string `json:"sha256"`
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
	// +kubebuilder:validation:XValidation:rule="has(self.value) || has(self.secret)",message="host needs a value or a secret reference"
	Host SecretOption `json:"host"`
	// +kubebuilder:validation:XValidation:rule="has(self.value) || has(self.secret)",message="port needs a value or a secret reference"
	Port SecretOption `json:"port"`
	// +kubebuilder:validation:XValidation:rule="has(self.value) || has(self.secret)",message="user needs a value or a secret reference"
	User SecretOption `json:"user"`
	// +kubebuilder:validation:XValidation:rule="!has(self.value)",message="credentials must be a secret reference (secret:), not an inline value"
	// +kubebuilder:validation:XValidation:rule="has(self.secret)",message="database password must reference a secret"
	Password SecretOption `json:"password"`
}

// +kubebuilder:validation:XValidation:rule="!(has(self.value) && has(self.secret))",message="set value or secret, not both"
// +kubebuilder:validation:XValidation:rule="has(self.value) || has(self.secret)",message="a substitution needs a value or a secret reference"
type SecretOptionVar struct {
	Name   string                `json:"name"`
	Value  string                `json:"value,omitempty"`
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
