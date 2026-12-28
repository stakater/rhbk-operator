package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	ssov1alpha1 "github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/resources/rhbk"
)

// TEN.1 (#14): control-plane upgrade independence. Two teams, two
// namespaces, two versions; upgrading one instance must touch nothing of
// the other's. Live-cluster proof is #23/#24.
var _ = Describe("Per-team tenancy", func() {
	ctx := context.Background()
	const digest = "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

	teamKeycloak := func(name, namespace, version string) *ssov1alpha1.Keycloak {
		return &ssov1alpha1.Keycloak{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: ssov1alpha1.KeycloakSpec{
				Instances: &[]int32{1}[0],
				Version:   version,
				Database: &ssov1alpha1.PostgresDatabase{
					Host: ssov1alpha1.SecretOption{Value: "db." + namespace},
					Port: ssov1alpha1.SecretOption{Value: "5432"},
					User: ssov1alpha1.SecretOption{Value: "rhbk"},
					Password: ssov1alpha1.SecretOption{Secret: &v1.SecretKeySelector{
						LocalObjectReference: v1.LocalObjectReference{Name: "db"},
						Key:                  "password",
					}},
				},
			},
		}
	}

	It("upgrades one team's instance without touching another's", func() {
		for _, ns := range []string{"team-a", "team-b"} {
			Expect(client.IgnoreAlreadyExists(k8sClient.Create(ctx, &v1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: ns},
			}))).To(Succeed())
		}

		kcA := teamKeycloak("sso", "team-a", "26.0-6")
		kcB := teamKeycloak("sso", "team-b", "26.2-1")
		Expect(k8sClient.Create(ctx, kcA)).To(Succeed())
		defer DeleteIfExist(ctx, kcA)
		Expect(k8sClient.Create(ctx, kcB)).To(Succeed())
		defer DeleteIfExist(ctx, kcB)

		By("each instance reconciles to its own version")
		ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kcA))
		ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kcB))

		stsA := GetKeycloakStatefulSet(ctx, kcA)
		stsB := GetKeycloakStatefulSet(ctx, kcB)
		Expect(stsA.Spec.Template.Spec.Containers[0].Image).To(ContainSubstring("26.0-6"))
		Expect(stsB.Spec.Template.Spec.Containers[0].Image).To(ContainSubstring("26.2-1"))

		By("upgrading team-a to a digest-pinned version")
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(kcA), kcA)).To(Succeed())
		kcA.Spec.Version = "26.2-1@" + digest
		Expect(k8sClient.Update(ctx, kcA)).To(Succeed())
		ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kcA))

		upgradedA := GetKeycloakStatefulSet(ctx, kcA)
		Expect(upgradedA.Spec.Template.Spec.Containers[0].Image).To(
			Equal("registry.redhat.io/rhbk/keycloak-rhel9:26.2-1@" + digest))
		Expect(upgradedA.Spec.Template.Spec.Containers[0].ImagePullPolicy).To(Equal(v1.PullIfNotPresent))

		By("team-b's StatefulSet is byte-identical to before the upgrade")
		untouchedB := GetKeycloakStatefulSet(ctx, kcB)
		Expect(untouchedB.ResourceVersion).To(Equal(stsB.ResourceVersion))
		Expect(untouchedB.Spec.Template.Spec.Containers[0].Image).To(ContainSubstring("26.2-1"))

		By("each namespace holds its own NetworkPolicy")
		for _, kc := range []*ssov1alpha1.Keycloak{kcA, kcB} {
			np := &networkingv1.NetworkPolicy{}
			Expect(k8sClient.Get(ctx, client.ObjectKey{
				Name:      rhbk.GetNetworkPolicyName(kc),
				Namespace: kc.Namespace,
			}, np)).To(Succeed())
			Expect(HasOwnerRef(kc, np)).To(BeTrue())
		}
	})
})
