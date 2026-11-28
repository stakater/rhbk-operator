package rhbk

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(v1alpha1.AddToScheme(scheme))
	return scheme
}

func buildStatefulSet(t *testing.T, cr *v1alpha1.Keycloak) *appsv1.StatefulSet {
	t.Helper()
	ks := &RHBKStatefulSet{
		Keycloak: cr,
		HostName: "sso.apps.example.com",
		Scheme:   testScheme(t),
		Resource: &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      GetStatefulSetName(cr),
				Namespace: cr.Namespace,
			},
		},
	}
	if err := ks.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	return ks.Resource
}

func assertRestrictedContainer(t *testing.T, name string, sc *corev1.SecurityContext) {
	t.Helper()
	if sc == nil {
		t.Fatalf("container %q has no securityContext", name)
	}
	if sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
		t.Errorf("container %q: allowPrivilegeEscalation must be false", name)
	}
	if sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot {
		t.Errorf("container %q: runAsNonRoot must be true", name)
	}
	if sc.Capabilities == nil || len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" {
		t.Errorf("container %q: capabilities must drop ALL, got %+v", name, sc.Capabilities)
	}
	if sc.SeccompProfile == nil || sc.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
		t.Errorf("container %q: seccompProfile must be RuntimeDefault, got %+v", name, sc.SeccompProfile)
	}
	if sc.RunAsUser != nil {
		t.Errorf("container %q: runAsUser must not be set (OpenShift assigns it), got %d", name, *sc.RunAsUser)
	}
}

func baseKeycloak(providers []v1alpha1.Provider) *v1alpha1.Keycloak {
	one := int32(1)
	return &v1alpha1.Keycloak{
		ObjectMeta: metav1.ObjectMeta{Name: "kc", Namespace: "team-a"},
		Spec: v1alpha1.KeycloakSpec{
			Instances: &one,
			Admin: v1alpha1.AdminUser{
				Username: v1alpha1.SecretOption{Value: "admin"},
				Password: v1alpha1.SecretOption{Value: "admin"},
			},
			Providers: providers,
		},
	}
}

func TestImageReference(t *testing.T) {
	const digest = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	tests := []struct {
		name       string
		version    string
		wantImage  string
		wantPolicy corev1.PullPolicy
	}{
		{
			name:       "mutable tag keeps PullAlways",
			version:    "26.0-6",
			wantImage:  "registry.redhat.io/rhbk/keycloak-rhel9:26.0-6",
			wantPolicy: corev1.PullAlways,
		},
		{
			name:       "tag with digest pins by digest",
			version:    "26.0-6@" + digest,
			wantImage:  "registry.redhat.io/rhbk/keycloak-rhel9:26.0-6@" + digest,
			wantPolicy: corev1.PullIfNotPresent,
		},
		{
			name:       "bare digest pins by digest",
			version:    digest,
			wantImage:  "registry.redhat.io/rhbk/keycloak-rhel9@" + digest,
			wantPolicy: corev1.PullIfNotPresent,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			image, policy := ImageReference(tc.version)
			if image != tc.wantImage {
				t.Errorf("image = %q, want %q", image, tc.wantImage)
			}
			if policy != tc.wantPolicy {
				t.Errorf("pullPolicy = %q, want %q", policy, tc.wantPolicy)
			}

			cr := baseKeycloak(nil)
			cr.Spec.Version = tc.version
			sts := buildStatefulSet(t, cr)
			c := sts.Spec.Template.Spec.Containers[0]
			if c.Image != tc.wantImage || c.ImagePullPolicy != tc.wantPolicy {
				t.Errorf("Build(): image %q policy %q, want %q / %q", c.Image, c.ImagePullPolicy, tc.wantImage, tc.wantPolicy)
			}
		})
	}
}

func TestVerboseIsOptIn(t *testing.T) {
	quiet := buildStatefulSet(t, baseKeycloak(nil))
	for _, arg := range quiet.Spec.Template.Spec.Containers[0].Args {
		if arg == "--verbose" {
			t.Error("default instance must not run with --verbose (SEC.9)")
		}
	}

	cr := baseKeycloak(nil)
	cr.Spec.Verbose = true
	loud := buildStatefulSet(t, cr)
	found := false
	for _, arg := range loud.Spec.Template.Spec.Containers[0].Args {
		if arg == "--verbose" {
			found = true
		}
	}
	if !found {
		t.Error("spec.verbose: true must add --verbose")
	}
}

func TestBuildSetsRestrictedSecurityContext(t *testing.T) {
	tests := []struct {
		name      string
		providers []v1alpha1.Provider
	}{
		{name: "without providers"},
		{
			name: "with provider init container",
			providers: []v1alpha1.Provider{
				{
					Name: "metrics-spi.jar",
					URL:  v1alpha1.SecretOption{Value: "https://example.com/metrics-spi.jar"},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sts := buildStatefulSet(t, baseKeycloak(tc.providers))
			podSpec := sts.Spec.Template.Spec

			podSC := podSpec.SecurityContext
			if podSC == nil {
				t.Fatal("pod has no securityContext")
			}
			if podSC.RunAsNonRoot == nil || !*podSC.RunAsNonRoot {
				t.Error("pod: runAsNonRoot must be true")
			}
			if podSC.SeccompProfile == nil || podSC.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
				t.Errorf("pod: seccompProfile must be RuntimeDefault, got %+v", podSC.SeccompProfile)
			}
			if podSC.RunAsUser != nil {
				t.Errorf("pod: runAsUser must not be set (OpenShift assigns it), got %d", *podSC.RunAsUser)
			}
			if podSC.FSGroup != nil {
				t.Errorf("pod: fsGroup must not be set (OpenShift assigns it), got %d", *podSC.FSGroup)
			}

			for _, c := range podSpec.Containers {
				assertRestrictedContainer(t, c.Name, c.SecurityContext)
			}

			if len(tc.providers) > 0 && len(podSpec.InitContainers) == 0 {
				t.Fatal("expected provider init container")
			}
			for _, c := range podSpec.InitContainers {
				assertRestrictedContainer(t, "init/"+c.Name, c.SecurityContext)
			}
		})
	}
}
