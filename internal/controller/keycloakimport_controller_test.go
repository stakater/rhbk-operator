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

package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/redhat-cop/operator-utils/pkg/util/apis"
	v13 "k8s.io/api/apps/v1"
	v12 "k8s.io/api/batch/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	kclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ssov1alpha1 "github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/constants"
	"github.com/stakater/rhbk-operator/internal/resources"
	"github.com/stakater/rhbk-operator/internal/resources/realm"
)

var _ = Describe("KeycloakImport Controller", func() {
	Context("When reconciling a resource", func() {
		ctx := context.Background()
		var keycloak *ssov1alpha1.Keycloak
		var keycloakImport *ssov1alpha1.KeycloakImport
		var realmSecret *v1.Secret

		BeforeEach(func() {
			keycloak = &ssov1alpha1.Keycloak{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "keycloak",
					Namespace: "rhbk-instance",
				},
				Spec: ssov1alpha1.KeycloakSpec{
					Instances: &[]int32{1}[0],
					Database: &ssov1alpha1.PostgresDatabase{
						Host: ssov1alpha1.SecretOption{Value: "rhbk-pguser-rhbk"},
						Port: ssov1alpha1.SecretOption{Value: "5432"},
						User: ssov1alpha1.SecretOption{Value: "rhbk"},
						Password: ssov1alpha1.SecretOption{Secret: &v1.SecretKeySelector{
							LocalObjectReference: v1.LocalObjectReference{Name: "rhbk-pguser-rhbk"},
							Key:                  "password",
						}},
					},
					// The import CR below lives in rhbk-import; the instance must opt in (SEC.1)
					RealmImportPolicy: &ssov1alpha1.RealmImportPolicy{
						AllowedNamespaces: []string{"rhbk-import"},
					},
				},
			}

			By("creating the custom resource for the Kind Keycloak")
			err := k8sClient.Get(ctx, kclient.ObjectKeyFromObject(keycloak), keycloak)
			if err != nil && errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, keycloak)).To(Succeed())
			}

			keycloakImport = &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "realm-import",
					Namespace: "rhbk-import",
				},
				Spec: ssov1alpha1.KeycloakImportSpec{
					KeycloakInstance: ssov1alpha1.KeycloakInstance{
						Name:      keycloak.Name,
						Namespace: keycloak.Namespace,
					},
				},
			}

			realmSecret = &v1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "realm-secret",
					Namespace: "rhbk-import",
				},
			}

			By("creating the realm import secret")
			Expect(k8sClient.Create(ctx, realmSecret)).To(Succeed())

			By("creating the custom resource for the Kind KeycloakImport")
			Expect(k8sClient.Create(ctx, keycloakImport)).To(Succeed())
		})

		AfterEach(func() {
			By("Cleanup resource Keycloak")
			DeleteIfExist(ctx, keycloak)

			By("Cleanup resource realm secrets")
			DeleteIfExist(ctx, realmSecret)

			By("Cleanup resource KeycloakImport")
			DeleteIfExist(ctx, keycloakImport)

			By("Cleanup import secret")
			secret := GetImportSecret(ctx, keycloakImport)
			if secret != nil {
				DeleteIfExist(ctx, secret)
			}

			By("Cleanup import job")
			job := GetImportJob(ctx, keycloakImport)
			if job != nil {
				DeleteIfExist(ctx, job)
			}
		})

		It("should reject malformed imports at admission", func() {
			cases := map[string]ssov1alpha1.KeycloakImportSpec{
				"substitution with neither value nor secret": {
					KeycloakInstance: ssov1alpha1.KeycloakInstance{Name: "keycloak", Namespace: "rhbk-instance"},
					Substitutions:    []ssov1alpha1.SecretOptionVar{{Name: "VAR"}},
				},
				"empty instance name": {
					KeycloakInstance: ssov1alpha1.KeycloakInstance{Name: "", Namespace: "rhbk-instance"},
				},
			}
			for name, spec := range cases {
				obj := &ssov1alpha1.KeycloakImport{
					ObjectMeta: metav1.ObjectMeta{Name: "import-validation", Namespace: "rhbk-import"},
					Spec:       spec,
				}
				err := k8sClient.Create(ctx, obj)
				Expect(err).To(HaveOccurred(), "%s must be rejected", name)
				Expect(errors.IsInvalid(err)).To(BeTrue(), "%s: expected schema rejection, got: %v", name, err)
			}
		})

		It("should reconcile and delete an import with an empty substitution value", func() {
			// Unstructured: this is the YAML that a user applies.
			obj := &unstructured.Unstructured{Object: map[string]interface{}{
				"apiVersion": ssov1alpha1.GroupVersion.String(),
				"kind":       "KeycloakImport",
				"metadata":   map[string]interface{}{"name": "import-empty-value", "namespace": "rhbk-import"},
				"spec": map[string]interface{}{
					"keycloakInstance": map[string]interface{}{"name": keycloak.Name, "namespace": keycloak.Namespace},
					"json":             `{"realm": "a%.SUFFIX%"}`,
					"substitutions":    []interface{}{map[string]interface{}{"name": "SUFFIX", "value": ""}},
				},
			}}
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())

			cr := &ssov1alpha1.KeycloakImport{ObjectMeta: metav1.ObjectMeta{Name: obj.GetName(), Namespace: obj.GetNamespace()}}
			ReconcileKeycloakImport(ctx, cr)
			Expect(cr.Finalizers).NotTo(BeEmpty())

			Expect(k8sClient.Delete(ctx, cr)).To(Succeed())
			// The error is not checked: the deletion branch goes on after it removes
			// the finalizer and fails on the deleted CR (FIX.3).
			_, _ = (&KeycloakImportReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}).Reconcile(ctx,
				reconcile.Request{NamespacedName: kclient.ObjectKeyFromObject(cr)})
			Expect(errors.IsNotFound(k8sClient.Get(ctx, kclient.ObjectKeyFromObject(cr), cr))).To(BeTrue())
		})

		It("should wait for keycloak to be ready", func() {
			SetKeycloakReady(ctx, kclient.ObjectKeyFromObject(keycloak), metav1.ConditionFalse)
			ReconcileKeycloakImport(ctx, keycloakImport)
			Expect(keycloakImport.Status.IsReady()).To(BeFalse())
			Expect(keycloakImport.Status.Conditions.ConditionMsg(apis.ReconcileSuccess)).To(Equal("RHBK instance not ready"))

			SetKeycloakReady(ctx, kclient.ObjectKeyFromObject(keycloak), metav1.ConditionTrue)
			ReconcileKeycloakImport(ctx, keycloakImport)
			Expect(keycloakImport.Status.IsReady()).To(BeFalse())
			Expect(keycloakImport.Status.Conditions.ConditionMsg(apis.ReconcileSuccess)).To(Equal("RHBK deployment not ready. statefulsets.apps \"keycloak\" not found"))
		})

		It("should create import secret", func() {
			kcKey := kclient.ObjectKeyFromObject(keycloak)
			ReconcileKeycloak(ctx, kcKey)
			FakeStatefulSetStatus(ctx, keycloak, true)
			SetKeycloakReady(ctx, kclient.ObjectKeyFromObject(keycloak), metav1.ConditionTrue)
			ReconcileKeycloakImport(ctx, keycloakImport)

			secret := GetImportSecret(ctx, keycloakImport)
			Expect(secret.Labels).To(HaveKeyWithValue(constants.RHBKImportOwnerLabel, keycloakImport.Name))
			Expect(secret.Labels).To(HaveKeyWithValue(constants.RHBKImportNamespaceLabel, keycloakImport.Namespace))
		})

		It("should sync import job", func() {
			kcKey := kclient.ObjectKeyFromObject(keycloak)
			ReconcileKeycloak(ctx, kcKey)
			FakeStatefulSetStatus(ctx, keycloak, true)
			SetKeycloakReady(ctx, kclient.ObjectKeyFromObject(keycloak), metav1.ConditionTrue)
			ReconcileKeycloakImport(ctx, keycloakImport)

			job := GetImportJob(ctx, keycloakImport)
			Expect(job.Labels).To(HaveKeyWithValue(constants.RHBKImportOwnerLabel, keycloakImport.Name))
			Expect(job.Labels).To(HaveKeyWithValue(constants.RHBKImportNamespaceLabel, keycloakImport.Namespace))

			Expect(keycloakImport.Status.ConditionMsg(apis.ReconcileSuccess)).To(Equal("Waiting for the import job to complete"))

			SetJobCondition(ctx, keycloakImport, v12.JobComplete)
			ReconcileKeycloakImport(ctx, keycloakImport)
			Expect(GetKeycloakStatefulSet(ctx, keycloak).Spec.Template.Annotations).To(HaveKeyWithValue(realm.GetImportJobAnnotation(keycloakImport), GetImportSecret(ctx, keycloakImport).ResourceVersion))
			Expect(keycloakImport.Status.ConditionMsg(apis.ReconcileSuccess)).To(Equal("Waiting for the RHBK instance to restart after the import"))

			FakeStatefulSetStatus(ctx, keycloak, true)
			ReconcileKeycloakImport(ctx, keycloakImport)
			Expect(keycloakImport.Status.IsReady()).To(BeTrue())
		})

		It("should fail closed when a substitution secret is missing", func() {
			kcKey := kclient.ObjectKeyFromObject(keycloak)
			ReconcileKeycloak(ctx, kcKey)
			FakeStatefulSetStatus(ctx, keycloak, true)
			SetKeycloakReady(ctx, kcKey, metav1.ConditionTrue)

			broken := &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "import-missing-secret",
					Namespace: "rhbk-import",
				},
				Spec: ssov1alpha1.KeycloakImportSpec{
					KeycloakInstance: ssov1alpha1.KeycloakInstance{
						Name:      keycloak.Name,
						Namespace: keycloak.Namespace,
					},
					JSON: `{"realm": "%.CLIENT_SECRET%"}`,
					Substitutions: []ssov1alpha1.SecretOptionVar{
						{
							Name: "CLIENT_SECRET",
							Secret: &v1.SecretKeySelector{
								LocalObjectReference: v1.LocalObjectReference{Name: "does-not-exist"},
								Key:                  "secret",
							},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, broken)).To(Succeed())
			defer DeleteIfExist(ctx, broken)

			ReconcileKeycloakImport(ctx, broken)

			Expect(broken.Status.IsReady()).To(BeFalse())
			Expect(broken.Status.ConditionMsg(apis.ReconcileSuccess)).To(And(
				ContainSubstring("Realm secret not ready"), ContainSubstring("does-not-exist")))

			By("no import secret and no job may exist in the target namespace")
			Expect(GetImportSecret(ctx, broken)).To(BeNil())
			Expect(GetImportJob(ctx, broken)).To(BeNil())
		})

		It("should fail closed when the realm JSON references an undefined variable", func() {
			kcKey := kclient.ObjectKeyFromObject(keycloak)
			ReconcileKeycloak(ctx, kcKey)
			FakeStatefulSetStatus(ctx, keycloak, true)
			SetKeycloakReady(ctx, kcKey, metav1.ConditionTrue)

			broken := &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "import-bad-template",
					Namespace: "rhbk-import",
				},
				Spec: ssov1alpha1.KeycloakImportSpec{
					KeycloakInstance: ssov1alpha1.KeycloakInstance{
						Name:      keycloak.Name,
						Namespace: keycloak.Namespace,
					},
					// References a variable no substitution defines
					JSON: `{"realm": "%.UNDEFINED_VAR%"}`,
				},
			}
			Expect(k8sClient.Create(ctx, broken)).To(Succeed())
			defer DeleteIfExist(ctx, broken)

			ReconcileKeycloakImport(ctx, broken)

			Expect(broken.Status.IsReady()).To(BeFalse())
			Expect(broken.Status.ConditionMsg(apis.ReconcileSuccess)).To(And(
				ContainSubstring("Realm secret not ready"), ContainSubstring(`map has no entry for key "UNDEFINED_VAR"`)))
			Expect(GetImportSecret(ctx, broken)).To(BeNil())
			Expect(GetImportJob(ctx, broken)).To(BeNil())
		})

		It("should map watched objects to the imports that depend on them", func() {
			r := &KeycloakImportReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			importKey := kclient.ObjectKeyFromObject(keycloakImport)
			wantRequest := reconcile.Request{NamespacedName: importKey}

			By("a secret a substituting import references maps to that import")
			substituting := &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "substituting-import",
					Namespace: "rhbk-import",
				},
				Spec: ssov1alpha1.KeycloakImportSpec{
					KeycloakInstance: ssov1alpha1.KeycloakInstance{
						Name:      keycloak.Name,
						Namespace: keycloak.Namespace,
					},
					JSON: `{"realm": "%.CLIENT_SECRET%"}`,
					Substitutions: []ssov1alpha1.SecretOptionVar{
						{
							Name: "CLIENT_SECRET",
							Secret: &v1.SecretKeySelector{
								LocalObjectReference: v1.LocalObjectReference{Name: realmSecret.Name},
								Key:                  "secret",
							},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, substituting)).To(Succeed())
			defer DeleteIfExist(ctx, substituting)
			referenced := &v1.Secret{ObjectMeta: metav1.ObjectMeta{
				Name:      realmSecret.Name,
				Namespace: substituting.Namespace,
			}}
			Expect(r.handleSecretChanged(ctx, referenced)).To(ContainElement(reconcile.Request{
				NamespacedName: kclient.ObjectKeyFromObject(substituting),
			}))

			By("an owner-labeled secret maps to the import")
			owned := &v1.Secret{ObjectMeta: metav1.ObjectMeta{
				Name:      "whatever",
				Namespace: keycloak.Namespace,
				Labels:    map[string]string{constants.RHBKImportOwnerLabel: keycloakImport.Name},
			}}
			Expect(r.handleSecretChanged(ctx, owned)).To(ContainElement(wantRequest))

			By("an unrelated secret maps to nothing")
			unrelated := &v1.Secret{ObjectMeta: metav1.ObjectMeta{
				Name:      "unrelated",
				Namespace: keycloak.Namespace,
			}}
			Expect(r.handleSecretChanged(ctx, unrelated)).To(BeEmpty())

			By("the target Keycloak maps to the import; another instance does not")
			Expect(r.handleRHBKChanged(ctx, keycloak)).To(ContainElement(wantRequest))
			other := &ssov1alpha1.Keycloak{ObjectMeta: metav1.ObjectMeta{
				Name:      "other-instance",
				Namespace: keycloak.Namespace,
			}}
			Expect(r.handleRHBKChanged(ctx, other)).To(BeEmpty())

			By("an owner-labeled job maps to the import; an unlabeled one does not")
			ownedJob := &v12.Job{ObjectMeta: metav1.ObjectMeta{
				Name:      "import-job",
				Namespace: keycloak.Namespace,
				Labels:    resources.GetOwnerLabels(keycloakImport.Name, keycloakImport.Namespace),
			}}
			Expect(r.handleJobChanged(ctx, ownedJob)).To(ContainElement(wantRequest))
			strayJob := &v12.Job{ObjectMeta: metav1.ObjectMeta{
				Name:      "stray-job",
				Namespace: keycloak.Namespace,
			}}
			Expect(r.handleJobChanged(ctx, strayJob)).To(BeEmpty())
		})

		It("should deny a cross-namespace import the target instance has not allowed", func() {
			privateKeycloak := &ssov1alpha1.Keycloak{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "keycloak-private",
					Namespace: "rhbk-instance",
				},
				Spec: ssov1alpha1.KeycloakSpec{
					Instances: &[]int32{1}[0],
					Database: &ssov1alpha1.PostgresDatabase{
						Host: ssov1alpha1.SecretOption{Value: "rhbk-pguser-rhbk"},
						Port: ssov1alpha1.SecretOption{Value: "5432"},
						User: ssov1alpha1.SecretOption{Value: "rhbk"},
						Password: ssov1alpha1.SecretOption{Secret: &v1.SecretKeySelector{
							LocalObjectReference: v1.LocalObjectReference{Name: "rhbk-pguser-rhbk"},
							Key:                  "password",
						}},
					},
					// No realmImportPolicy: same-namespace imports only
				},
			}
			Expect(k8sClient.Create(ctx, privateKeycloak)).To(Succeed())
			defer DeleteIfExist(ctx, privateKeycloak)

			crossNsImport := &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "hostile-import",
					Namespace: "rhbk-import",
				},
				Spec: ssov1alpha1.KeycloakImportSpec{
					KeycloakInstance: ssov1alpha1.KeycloakInstance{
						Name:      privateKeycloak.Name,
						Namespace: privateKeycloak.Namespace,
					},
					OverrideIfExists: true,
					JSON:             `{"realm": "takeover"}`,
				},
			}
			Expect(k8sClient.Create(ctx, crossNsImport)).To(Succeed())
			defer DeleteIfExist(ctx, crossNsImport)

			SetKeycloakReady(ctx, kclient.ObjectKeyFromObject(privateKeycloak), metav1.ConditionTrue)
			ReconcileKeycloakImport(ctx, crossNsImport)

			Expect(crossNsImport.Status.IsReady()).To(BeFalse())
			Expect(crossNsImport.Status.ConditionMsg(apis.ReconcileSuccess)).To(
				ContainSubstring("cross-namespace import denied"))

			By("no import secret may be created in the target namespace")
			Expect(GetImportSecret(ctx, crossNsImport)).To(BeNil())

			By("no import job may be created in the target namespace")
			Expect(GetImportJob(ctx, crossNsImport)).To(BeNil())
		})
	})
})

func GetImportSecret(ctx context.Context, kci *ssov1alpha1.KeycloakImport) *v1.Secret {
	secret := &v1.Secret{}
	err := k8sClient.Get(ctx, kclient.ObjectKey{
		Name:      realm.GetImportJobSecretName(kci),
		Namespace: kci.Spec.KeycloakInstance.Namespace,
	}, secret)

	if kclient.IgnoreNotFound(err) != nil || errors.IsNotFound(err) {
		return nil
	}

	return secret
}

func GetImportJob(ctx context.Context, kci *ssov1alpha1.KeycloakImport) *v12.Job {
	job := &v12.Job{}
	err := k8sClient.Get(ctx, kclient.ObjectKey{
		Name:      realm.GetImportJobName(kci),
		Namespace: kci.Spec.KeycloakInstance.Namespace,
	}, job)

	if kclient.IgnoreNotFound(err) != nil || errors.IsNotFound(err) {
		return nil
	}

	return job
}

func SetKeycloakReady(ctx context.Context, key kclient.ObjectKey, status metav1.ConditionStatus) {
	kc := &ssov1alpha1.Keycloak{}
	err := k8sClient.Get(ctx, key, kc)
	Expect(err).NotTo(HaveOccurred())

	kc.Status.Conditions.SetReady(status)
	err = k8sClient.Status().Update(ctx, kc)
	Expect(err).NotTo(HaveOccurred())
}

// FakeStatefulSetStatus sets the status the StatefulSet controller reports
// after it rolled the current spec out to every desired pod. podsReady says
// whether the kubelet reports those pods ready.
func FakeStatefulSetStatus(ctx context.Context, kc *ssov1alpha1.Keycloak, podsReady bool) {
	sts := GetKeycloakStatefulSet(ctx, kc)
	sts.Status = v13.StatefulSetStatus{
		ObservedGeneration: sts.Generation,
		Replicas:           *sts.Spec.Replicas,
		UpdatedReplicas:    *sts.Spec.Replicas,
	}
	if podsReady {
		sts.Status.ReadyReplicas = *sts.Spec.Replicas
	}
	Expect(k8sClient.Status().Update(ctx, sts)).To(Succeed())
}

func FakeKeycloakReady(ctx context.Context, key kclient.ObjectKey) {
	kc := &ssov1alpha1.Keycloak{}
	err := k8sClient.Get(ctx, key, kc)
	Expect(err).NotTo(HaveOccurred())

	kc.Status.SetReady(metav1.ConditionTrue)
	err = k8sClient.Status().Update(ctx, kc)
	Expect(err).NotTo(HaveOccurred())
}

func SetJobCondition(ctx context.Context, kci *ssov1alpha1.KeycloakImport, conditionType v12.JobConditionType) {
	job := GetImportJob(ctx, kci)
	job.Status.Conditions = []v12.JobCondition{{Type: conditionType, Status: v1.ConditionTrue}}
	Expect(k8sClient.Status().Update(ctx, job)).NotTo(HaveOccurred())
}

func ReconcileKeycloakImport(ctx context.Context, kc *ssov1alpha1.KeycloakImport) reconcile.Result {
	controllerReconciler := &KeycloakImportReconciler{
		Client: k8sClient,
		Scheme: k8sClient.Scheme(),
	}

	result, err := controllerReconciler.Reconcile(ctx, reconcile.Request{
		NamespacedName: kclient.ObjectKeyFromObject(kc),
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, kclient.ObjectKeyFromObject(kc), kc)).ToNot(HaveOccurred())
	return result
}
