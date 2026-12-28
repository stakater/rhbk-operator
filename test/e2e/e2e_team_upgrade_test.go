package e2e

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	routev1 "github.com/openshift/api/route/v1"
	"github.com/redhat-cop/operator-utils/pkg/util/apis"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/resources"
	"github.com/stakater/rhbk-operator/test/utils"
)

// The upgrade under test. Set both variables to test another pair of tags of
// registry.redhat.io/rhbk/keycloak-rhel9.
var (
	fromVersion = envOr("E2E_RHBK_VERSION", "26.0-6")
	toVersion   = envOr("E2E_RHBK_UPGRADE_VERSION", "26.2-21")
)

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

const (
	teamInstance = "sso"
	// Both teams import a realm with this name, so any cross-talk between the
	// instances shows as the wrong display name.
	teamRealm = "customers"
)

// team is one tenant: a namespace with its own database, Keycloak and realm.
type team struct {
	namespace   string
	version     string
	instances   int
	displayName string
	keycloak    *utils.Keycloak
}

func (t *team) deploy() {
	vars := map[string]interface{}{
		"name":        teamInstance,
		"version":     t.version,
		"instances":   t.instances,
		"adminSecret": "admin-secret",
		"dbHost":      "postgres",
		"dbUser":      "e2e",
		"dbPassword":  "test123",
	}
	utils.ApplyFixtureTemplate("./test/e2e/fixtures/postgreSQL/admin-secret.yaml", t.namespace, vars)
	utils.ApplyFixtureTemplate("./test/e2e/fixtures/postgreSQL/rhbk_team.yaml", t.namespace, vars)
}

func (t *team) importRealm(name, targetNamespace string) *v1alpha1.KeycloakImport {
	vars := map[string]interface{}{
		"name":              name,
		"rhbkName":          teamInstance,
		"rhbkNamespace":     targetNamespace,
		"replacementSecret": name + "-secret",
		"secretValue":       base64.StdEncoding.EncodeToString([]byte(t.displayName)),
		"realmEnabled":      true,
	}
	utils.ApplyFixtureTemplate("./test/e2e/fixtures/realm-import/replacement_secret.yaml", t.namespace, vars)
	utils.ApplyFixtureTemplate("./test/e2e/fixtures/realm-import/realm.yaml", t.namespace, vars)

	return &v1alpha1.KeycloakImport{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: t.namespace}}
}

func (t *team) login() {
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "admin-secret", Namespace: t.namespace}}
	Expect(get(secret)).To(Succeed())
	route := &routev1.Route{ObjectMeta: metav1.ObjectMeta{Name: teamInstance, Namespace: t.namespace}}
	Expect(get(route)).To(Succeed())

	t.keycloak = utils.NewKeycloak("https://"+route.Spec.Host,
		string(secret.Data["username"]), string(secret.Data["password"]))
	Eventually(func() error {
		_, err := t.keycloak.AdminLogin("master")
		return err
	}, "1m", "1s").Should(Succeed())
}

func (t *team) realmDisplayName() (string, error) {
	realm, err := t.keycloak.GetRealm(teamRealm)
	if err != nil {
		return "", err
	}
	if realm.DisplayName == nil {
		return "", fmt.Errorf("realm %s has no display name", teamRealm)
	}
	return *realm.DisplayName, nil
}

func (t *team) cr() *v1alpha1.Keycloak {
	return &v1alpha1.Keycloak{ObjectMeta: metav1.ObjectMeta{Name: teamInstance, Namespace: t.namespace}}
}

func (t *team) waitReady() {
	kc := t.cr()
	utils.WaitForResource(kc, func() bool { return kc.Status.IsReady() }, "15m", "2s")
}

// pods returns the Keycloak pods. The pod of an import Job has the same labels,
// so the owner decides.
func (t *team) pods() ([]corev1.Pod, error) {
	list := &corev1.PodList{}
	err := utils.TestEnvironment.K8sClient.List(context.Background(), list, client.InNamespace(t.namespace))
	if err != nil {
		return nil, err
	}

	var pods []corev1.Pod
	for _, pod := range list.Items {
		if owner := metav1.GetControllerOf(&pod); owner != nil && owner.Kind == "StatefulSet" {
			pods = append(pods, pod)
		}
	}
	return pods, nil
}

// podIdentity changes when a pod is replaced or one of its containers restarts.
func (t *team) podIdentity() []string {
	pods, err := t.pods()
	Expect(err).NotTo(HaveOccurred())

	var ids []string
	for _, pod := range pods {
		id := fmt.Sprintf("%s uid=%s started=%s", pod.Name, pod.UID, pod.Status.StartTime)
		for _, c := range pod.Status.ContainerStatuses {
			id += fmt.Sprintf(" %s restarts=%d", c.Name, c.RestartCount)
		}
		ids = append(ids, id)
	}
	return ids
}

func get(obj client.Object) error {
	return utils.TestEnvironment.K8sClient.Get(context.Background(), client.ObjectKeyFromObject(obj), obj)
}

// TEN.1 (#23, #24): a team upgrades its own instance, keeps its data, and
// touches nothing of the other team.
var _ = Describe("Per-team upgrade", Ordered, func() {
	teamA := &team{namespace: "e2e-team-a", version: fromVersion, instances: 2, displayName: "Team A"}
	teamB := &team{namespace: "e2e-team-b", version: toVersion, instances: 1, displayName: "Team B"}
	teams := []*team{teamA, teamB}

	// A user that no import contains: only the database can bring it through
	// the upgrade.
	const witness = "created-before-the-upgrade"

	BeforeAll(func() {
		By("creating namespaces")
		for _, t := range teams {
			_, err := utils.RunShell("oc", "new-project", t.namespace, "||", "oc", "project", t.namespace)
			Expect(err).NotTo(HaveOccurred())
		}
	})

	AfterAll(func() {
		By("removing namespaces")
		for _, t := range teams {
			_, err := utils.Run("oc", "delete", "project", t.namespace)
			Expect(err).NotTo(HaveOccurred())
		}
	})

	It("should run two teams on different versions", func() {
		for _, t := range teams {
			utils.CreatePostgresDB("postgres", "e2e", "test123", t.namespace)
			t.deploy()
		}
		var realms []*v1alpha1.KeycloakImport
		for _, t := range teams {
			t.waitReady()
			realms = append(realms, t.importRealm(teamRealm, t.namespace))
		}
		for i, t := range teams {
			utils.WaitForResource(realms[i], func() bool { return realms[i].Status.IsReady() }, "15m", "2s")
			t.waitReady()
			t.login()
			Eventually(t.realmDisplayName, "1m", "1s").Should(Equal(t.displayName))
		}
	})

	It("should deny an import into the other team's instance", func() {
		intruder := teamA.importRealm("intruder", teamB.namespace)
		Eventually(func() (string, error) {
			err := get(intruder)
			if c := meta.FindStatusCondition(intruder.Status.Conditions.Conditions, apis.ReconcileSuccess); c != nil {
				return c.Message, err
			}
			return "", err
		}, "1m", "1s").Should(ContainSubstring("cross-namespace import denied"))

		_, err := teamB.keycloak.GetRealm("intruder")
		Expect(utils.IsNotFound(err)).To(BeTrue(), "team B must not have the realm, got: %v", err)
	})

	It("should upgrade team A without a restart of team B", func() {
		Expect(teamA.keycloak.CreateUser(teamRealm, witness)).To(Succeed())
		podsBefore := teamB.podIdentity()
		Expect(podsBefore).NotTo(BeEmpty())

		By("bumping spec.version of team A")
		start := time.Now()
		teamA.version = toVersion
		teamA.deploy()

		By("waiting for the rollout of team A")
		var firstMixed, lastMixed time.Time
		Eventually(func() error {
			// Team B must stay ready at every sample, not only at the end.
			b := teamB.cr()
			if err := get(b); err != nil {
				return err
			}
			if !b.Status.IsReady() {
				return StopTrying("team B stopped being ready during the upgrade of team A")
			}

			pods, err := teamA.pods()
			if err != nil {
				return err
			}
			running := map[string]bool{}
			for _, pod := range pods {
				if pod.Status.Phase == corev1.PodRunning {
					running[pod.Spec.Containers[0].Image] = true
				}
			}
			if len(running) > 1 {
				lastMixed = time.Now()
				if firstMixed.IsZero() {
					firstMixed = lastMixed
				}
			}

			sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: teamInstance, Namespace: teamA.namespace}}
			if err := get(sts); err != nil {
				return err
			}
			want := "registry.redhat.io/rhbk/keycloak-rhel9:" + toVersion
			if image := sts.Spec.Template.Spec.Containers[0].Image; image != want {
				return fmt.Errorf("the StatefulSet still has image %s", image)
			}
			if !resources.IsStatefulSetReady(sts) {
				return fmt.Errorf("the rollout is not complete: %+v", sts.Status)
			}
			return nil
		}, "20m", "2s").Should(Succeed())
		teamA.waitReady()

		// Input for the update strategy decision in #9.
		AddReportEntry("rollout", fmt.Sprintf("%s to %s, %d replicas: %s in total, both versions ran together for %s",
			fromVersion, toVersion, teamA.instances,
			time.Since(start).Round(time.Second), lastMixed.Sub(firstMixed).Round(time.Second)))

		By("checking that team A kept its data")
		teamA.login()
		Eventually(teamA.realmDisplayName, "1m", "1s").Should(Equal(teamA.displayName))
		Expect(teamA.keycloak.HasUser(teamRealm, witness)).To(BeTrue())

		By("checking that team B is untouched")
		Expect(teamB.podIdentity()).To(Equal(podsBefore))
		Expect(teamB.realmDisplayName()).To(Equal(teamB.displayName))
		Expect(teamB.keycloak.HasUser(teamRealm, witness)).To(BeFalse())
	})
})
