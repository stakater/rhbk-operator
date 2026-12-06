package e2e

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/Nerzal/gocloak/v12"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	v13 "github.com/openshift/api/route/v1"
	"github.com/redhat-cop/operator-utils/pkg/util/apis"
	v12 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/test/utils"
)

var _ = Describe("RHBK", Ordered, func() {
	const rhbkNs = "rhbk-instance"
	realmNs := "e2e-realm"
	var kc *utils.Keycloak

	rhbkVars := map[string]interface{}{
		"name":           "e2e-rhbk",
		"dbUser":         "e2e",
		"dbPassword":     "test123",
		"adminSecret":    "admin-secret",
		"dbHost":         "e2e-rhbk",
		"realmNamespace": realmNs,
		"keytabSecret":   "rhbk-krb5-keytab",
		"keytabContent":  "e2e-dummy-keytab",
	}

	realmVars := map[string]interface{}{
		"name":              "simple-realm",
		"rhbkName":          rhbkVars["name"].(string),
		"rhbkNamespace":     rhbkNs,
		"replacementSecret": "simple-realm-secret",
		"secretValue":       base64.StdEncoding.EncodeToString([]byte("simple-realm")),
		"realmEnabled":      true,
	}

	BeforeAll(func() {
		By("creating namespaces")
		for _, ns := range []string{rhbkNs, realmNs} {
			_, err := utils.RunShell("oc", "new-project", ns, "||", "oc", "project", ns)
			Expect(err).NotTo(HaveOccurred())
		}
	})

	AfterAll(func() {
		By("removing namespaces")
		for _, ns := range []string{rhbkNs, realmNs} {
			_, err := utils.Run("oc", "delete", "project", ns)
			Expect(err).NotTo(HaveOccurred())
		}
	})

	Context("operator", func() {
		It("should create RHBK instance", func() {
			By("create postgres database")
			utils.CreatePostgresDB(
				rhbkVars["name"].(string),
				rhbkVars["dbUser"].(string),
				rhbkVars["dbPassword"].(string),
				rhbkNs,
			)

			By("deploying admin secrets")
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/postgreSQL/admin-secret.yaml", rhbkNs, rhbkVars)

			By("deploying rhbk instance before its keytab secret exists")
			_, err := utils.Run("oc", "delete", "secret", rhbkVars["keytabSecret"].(string), "-n", rhbkNs, "--ignore-not-found")
			Expect(err).NotTo(HaveOccurred())
			// A pod left by an aborted run has the file already; start a new one.
			_, err = utils.Run("oc", "delete", "pod", "e2e-rhbk-0", "-n", rhbkNs, "--ignore-not-found")
			Expect(err).NotTo(HaveOccurred())
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/postgreSQL/rhbk.yaml", rhbkNs, rhbkVars)

			By("waiting for the pod to report the missing keytab secret")
			Eventually(func() (string, error) {
				// Events outlive a pod; only this pod's events count.
				uid, err := utils.Run("oc", "get", "pod", "e2e-rhbk-0", "-n", rhbkNs, "-o", "jsonpath={.metadata.uid}")
				if err != nil {
					return "", err
				}
				return utils.Run("oc", "get", "events", "-n", rhbkNs,
					"--field-selector", "involvedObject.uid="+uid+",reason=FailedMount",
					"-o", "jsonpath={.items[*].message}")
			}, "3m", "2s").Should(ContainSubstring(rhbkVars["keytabSecret"].(string)))

			rhbk := &v1alpha1.Keycloak{
				ObjectMeta: v1.ObjectMeta{
					Name:      "e2e-rhbk",
					Namespace: rhbkNs,
				},
			}
			By("checking that the CR is not Ready while its pod waits")
			Consistently(func() (v1.ConditionStatus, error) {
				err := utils.TestEnvironment.K8sClient.Get(context.Background(), client.ObjectKeyFromObject(rhbk), rhbk)
				if c := meta.FindStatusCondition(rhbk.Status.Conditions.Conditions, apis.ReconcileSuccess); c != nil {
					return c.Status, err
				}
				return "missing", err
			}, "20s", "2s").Should(Equal(v1.ConditionFalse))

			By("deploying the keytab secret")
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/postgreSQL/krb5-keytab-secret.yaml", rhbkNs, rhbkVars)

			By("waiting for the instance to start with the keytab")
			utils.WaitForResource(rhbk, func() bool {
				return rhbk.Status.IsReady()
			}, "10m", "1s")
			utils.MatchYAMLResource(rhbk, "rhbk", "instance")

			By("logging in to rhbk instance")
			adminSecret := &v12.Secret{
				ObjectMeta: v1.ObjectMeta{
					Name:      rhbkVars["adminSecret"].(string),
					Namespace: rhbkNs,
				},
			}
			utils.WaitForResource(adminSecret, func() bool {
				return len(adminSecret.Data) > 0
			}, "10s", "1s")

			route := &v13.Route{
				ObjectMeta: v1.ObjectMeta{
					Name:      rhbkVars["name"].(string),
					Namespace: rhbkNs,
				},
			}

			utils.WaitForResource(route, func() bool {
				return route.Spec.Host != ""
			}, "1m", "1s")
			utils.MatchYAMLResource(route, "rhbk", "url")

			var token *gocloak.JWT
			kc = utils.NewKeycloak(
				fmt.Sprintf("https://%s", route.Spec.Host),
				string(adminSecret.Data["username"]),
				string(adminSecret.Data["password"]),
			)
			Eventually(func() error {
				res, err := kc.AdminLogin("master")
				token = res
				return err
			}, "1m", "1s").ShouldNot(HaveOccurred())
			Expect(token).ToNot(BeNil())
		})

		It("should let Keycloak read the mounted keytab under restricted-v2", func() {
			content, err := utils.Run("oc", "exec", "-n", rhbkNs, "e2e-rhbk-0", "-c", "rhbk",
				"--", "cat", "/etc/krb5.keytab")
			Expect(err).NotTo(HaveOccurred())
			Expect(content).To(Equal(rhbkVars["keytabContent"].(string)))
		})

		It("should deploy import realm", func() {
			By("creating realm")
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/realm-import/replacement_secret.yaml", realmNs, realmVars)
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/realm-import/realm.yaml", realmNs, realmVars)

			realm := &v1alpha1.KeycloakImport{
				ObjectMeta: v1.ObjectMeta{
					Name:      realmVars["name"].(string),
					Namespace: realmNs,
				},
			}
			// Ready waits for the import Job and the restart after it.
			utils.WaitForResource(realm, func() bool {
				return realm.Status.IsReady()
			}, "10m", "1s")

			utils.MatchYAMLResource(realm, "realm", "import")

			By("checking realm")
			var realmImport *gocloak.RealmRepresentation
			Eventually(func() error {
				res, err := kc.GetRealm(realmVars["name"].(string))
				realmImport = res
				return err
			}, "3m", "1s").ShouldNot(HaveOccurred())

			decodedValue, err := base64.StdEncoding.DecodeString(realmVars["secretValue"].(string))
			Expect(err).NotTo(HaveOccurred())
			Expect(*realmImport.DisplayName).To(Equal(string(decodedValue)))
		})

		It("should update realm when secret is updated", func() {
			By("updating secrets")
			displayName := "e2e-realm-updated"
			realmVars["secretValue"] = base64.StdEncoding.EncodeToString([]byte(displayName))
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/realm-import/replacement_secret.yaml", realmNs, realmVars)

			By("checking updated realm")
			Eventually(func() error {
				res, err := kc.GetRealm(realmVars["name"].(string))
				if err != nil || *res.DisplayName != displayName {
					return fmt.Errorf("Waiting for realm to be synced")
				}
				return err
			}, "3m", "1s").ShouldNot(HaveOccurred())
		})

		It("should update realm when spec is updated", func() {
			By("updating realm enabled status")
			realmVars["realmEnabled"] = false
			utils.ApplyFixtureTemplate("./test/e2e/fixtures/realm-import/realm.yaml", realmNs, realmVars)

			By("checking updated realm enabled status")
			Eventually(func() error {
				res, err := kc.GetRealm(realmVars["name"].(string))
				if err != nil || res.Enabled != nil && !*res.Enabled {
					return fmt.Errorf("Waiting for realm to be synced")
				}
				return err
			}, "3m", "1s").ShouldNot(HaveOccurred())
		})
	})
})
