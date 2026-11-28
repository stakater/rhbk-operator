package realm_test

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	appsv1 "k8s.io/api/apps/v1"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/resources/realm"
	"github.com/stakater/rhbk-operator/internal/resources/rhbk"
)

// The import job deep-copies the StatefulSet pod template; this pins that the
// restricted securityContext survives the clone (issue #6 / SEC.3).
func TestImportJobInheritsRestrictedSecurityContext(t *testing.T) {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(v1alpha1.AddToScheme(scheme))

	one := int32(1)
	kc := &v1alpha1.Keycloak{
		ObjectMeta: metav1.ObjectMeta{Name: "kc", Namespace: "team-a"},
		Spec: v1alpha1.KeycloakSpec{
			Instances: &one,
			Admin: v1alpha1.AdminUser{
				Username: v1alpha1.SecretOption{Value: "admin"},
				Password: v1alpha1.SecretOption{Value: "admin"},
			},
			Providers: []v1alpha1.Provider{
				{Name: "spi.jar", URL: v1alpha1.SecretOption{Value: "https://example.com/spi.jar"}},
			},
		},
	}

	ks := &rhbk.RHBKStatefulSet{
		Keycloak: kc,
		HostName: "sso.apps.example.com",
		Scheme:   scheme,
		Resource: &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{Name: "kc", Namespace: "team-a"},
		},
	}
	if err := ks.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}

	cr := &v1alpha1.KeycloakImport{
		ObjectMeta: metav1.ObjectMeta{Name: "realm", Namespace: "team-a"},
	}
	job, err := realm.Build(cr, ks.Resource, "rev1", false)
	if err != nil {
		t.Fatalf("realm.Build() failed: %v", err)
	}

	for _, arg := range job.Spec.Template.Spec.Containers[0].Args {
		if strings.Contains(arg, "--verbose") {
			t.Error("import job must not run kc.sh --verbose by default (SEC.9)")
		}
	}
	loud, err := realm.Build(cr, ks.Resource, "rev1", true)
	if err != nil {
		t.Fatalf("realm.Build(verbose) failed: %v", err)
	}
	if args := loud.Spec.Template.Spec.Containers[0].Args; !strings.Contains(strings.Join(args, " "), "--verbose") {
		t.Error("verbose=true must add --verbose to the import job")
	}

	podSpec := job.Spec.Template.Spec
	if podSpec.SecurityContext == nil || podSpec.SecurityContext.RunAsNonRoot == nil || !*podSpec.SecurityContext.RunAsNonRoot {
		t.Error("job pod: runAsNonRoot must be true")
	}

	for _, c := range append(podSpec.InitContainers, podSpec.Containers...) {
		sc := c.SecurityContext
		if sc == nil {
			t.Errorf("job container %q has no securityContext", c.Name)
			continue
		}
		if sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
			t.Errorf("job container %q: allowPrivilegeEscalation must be false", c.Name)
		}
		if sc.Capabilities == nil || len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" {
			t.Errorf("job container %q: capabilities must drop ALL", c.Name)
		}
	}
}
