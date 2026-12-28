package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/redhat-cop/operator-utils/pkg/util/apis"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ssov1alpha1 "github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/constants"
	"github.com/stakater/rhbk-operator/internal/resources/realm"
)

var _ = Describe("Honest readiness", func() {
	ctx := context.Background()

	// A pod spec change, as a team admin makes it.
	addSecretMount := func(kc *ssov1alpha1.Keycloak) {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(kc), kc)).To(Succeed())
		kc.Spec.SecretMounts = []ssov1alpha1.SecretMount{keytab}
		Expect(k8sClient.Update(ctx, kc)).To(Succeed())
	}

	isReady := func(kc *ssov1alpha1.Keycloak) bool {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(kc), kc)).To(Succeed())
		return kc.Status.IsReady()
	}

	DescribeTable("the StatefulSet watch passes an update when readiness changes",
		func(oldReady, newReady bool, want bool) {
			sts := func(ready bool) *appsv1.StatefulSet {
				s := &appsv1.StatefulSet{
					ObjectMeta: metav1.ObjectMeta{Generation: 1},
					Status:     appsv1.StatefulSetStatus{ObservedGeneration: 1, Replicas: 1, UpdatedReplicas: 1},
				}
				if ready {
					s.Status.ReadyReplicas = 1
				}
				return s
			}
			e := event.TypedUpdateEvent[client.Object]{ObjectOld: sts(oldReady), ObjectNew: sts(newReady)}
			Expect(statefulSetReadinessChanged(e)).To(Equal(want))
		},
		Entry("ready to not ready", true, false, true),
		Entry("not ready to ready", false, true, true),
		Entry("still ready", true, true, false),
		Entry("still not ready", false, false, false),
	)

	const running batchv1.JobConditionType = ""
	jobWith := func(condition batchv1.JobConditionType) *batchv1.Job {
		j := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{constants.RHBKImportOwnerLabel: "realm"}}}
		if condition != running {
			j.Status.Conditions = []batchv1.JobCondition{{Type: condition, Status: v1.ConditionTrue}}
		}
		return j
	}

	DescribeTable("the Job watch passes an update when the Job finishes",
		func(old, current batchv1.JobConditionType, want bool) {
			e := event.TypedUpdateEvent[client.Object]{ObjectOld: jobWith(old), ObjectNew: jobWith(current)}
			Expect(jobFinishedChanged(e)).To(Equal(want))
		},
		Entry("running to complete", running, batchv1.JobComplete, true),
		Entry("running to failed", running, batchv1.JobFailed, true),
		Entry("still running", running, running, false),
		Entry("still complete", batchv1.JobComplete, batchv1.JobComplete, false),
	)

	It("ignores Jobs that are not import Jobs", func() {
		other := &batchv1.Job{}
		done := &batchv1.Job{Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: v1.ConditionTrue}}}}
		Expect(jobFinishedChanged(event.TypedUpdateEvent[client.Object]{ObjectOld: other, ObjectNew: done})).To(BeFalse())
		Expect(unfinishedJobDeleted(event.TypedDeleteEvent[client.Object]{Object: other})).To(BeFalse())
	})

	It("returns a failed delete of an outdated import Job, so that it is retried", func() {
		kci := &ssov1alpha1.KeycloakImport{ObjectMeta: metav1.ObjectMeta{Name: "retry", Namespace: "rhbk-instance"}}
		built := &appsv1.StatefulSet{Spec: appsv1.StatefulSetSpec{Template: v1.PodTemplateSpec{
			Spec: v1.PodSpec{Containers: []v1.Container{{Name: "rhbk", Image: "rhbk:1"}}},
		}}}
		job, err := realm.Build(kci, built, "1", false)
		Expect(err).NotTo(HaveOccurred())
		changed := built.DeepCopy()
		changed.Spec.Template.Spec.Containers[0].Image = "rhbk:2"

		throttled := errors.NewTooManyRequests("slow down", 1)
		c := fake.NewClientBuilder().WithScheme(k8sClient.Scheme()).
			WithObjects(kci).WithStatusSubresource(kci).
			WithInterceptorFuncs(interceptor.Funcs{
				Delete: func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error { return throttled },
			}).Build()
		r := &KeycloakImportReconciler{Client: c, Scheme: c.Scheme()}

		_, err = r.handleUnfinishedJob(ctx, kci, job, changed)
		Expect(err).To(MatchError(throttled))
		Expect(kci.Status.ConditionMsg(apis.ReconcileSuccess)).To(HavePrefix("Failed to delete outdated import job"))
	})

	DescribeTable("the Job watch passes the deletion of a Job that did not complete",
		func(condition batchv1.JobConditionType, want bool) {
			Expect(unfinishedJobDeleted(event.TypedDeleteEvent[client.Object]{Object: jobWith(condition)})).To(Equal(want))
		},
		Entry("running", running, true),
		Entry("failed", batchv1.JobFailed, true),
		Entry("complete", batchv1.JobComplete, false),
	)

	It("reports a Keycloak as Ready only while its pod is ready on the current spec", func() {
		kc := newKeycloak("honest-kc")
		Expect(k8sClient.Create(ctx, kc)).To(Succeed())
		DeferCleanup(DeleteIfExist, ctx, kc)
		key := client.ObjectKeyFromObject(kc)

		By("a new StatefulSet has no status yet")
		ReconcileKeycloak(ctx, key)
		Expect(isReady(kc)).To(BeFalse(), "%v", kc.Status.Conditions)

		By("the pod waits in ContainerCreating, e.g. for a missing Secret")
		FakeStatefulSetStatus(ctx, kc, false)
		ReconcileKeycloak(ctx, key)
		Expect(isReady(kc)).To(BeFalse(), "%v", kc.Status.Conditions)

		By("the pod is ready")
		FakeStatefulSetStatus(ctx, kc, true)
		ReconcileKeycloak(ctx, key)
		Expect(isReady(kc)).To(BeTrue(), "%v", kc.Status.Conditions)

		By("a spec change that the StatefulSet controller has not seen yet")
		addSecretMount(kc)
		ReconcileKeycloak(ctx, key)
		Expect(isReady(kc)).To(BeFalse(), "%v", kc.Status.Conditions)
	})

	Context("with a realm import", func() {
		var kc *ssov1alpha1.Keycloak
		var kci *ssov1alpha1.KeycloakImport

		importMsg := func() string {
			return kci.Status.ConditionMsg(apis.ReconcileSuccess)
		}

		// The team admin changes the CR, the new pods become ready, and the
		// import reconciles.
		changePodSpec := func() {
			addSecretMount(kc)
			ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kc))
			FakeStatefulSetStatus(ctx, kc, true)
			SetKeycloakReady(ctx, client.ObjectKeyFromObject(kc), metav1.ConditionTrue)
			ReconcileKeycloakImport(ctx, kci)
		}

		// Kubernetes keeps a Job under foreground deletion until the garbage
		// collector removes its pods; envtest has no garbage collector.
		finishDeletion := func(job *batchv1.Job) {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), job)).To(Succeed())
			job.Finalizers = nil
			Expect(k8sClient.Update(ctx, job)).To(Succeed())
			Eventually(func() bool {
				return errors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}))
			}).Should(BeTrue())
		}

		BeforeEach(func() {
			kc = newKeycloak("honest-import-kc")
			Expect(k8sClient.Create(ctx, kc)).To(Succeed())
			DeferCleanup(DeleteIfExist, ctx, kc)
			kci = &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{Name: "honest-import", Namespace: kc.Namespace},
				Spec: ssov1alpha1.KeycloakImportSpec{
					KeycloakInstance: ssov1alpha1.KeycloakInstance{Name: kc.Name, Namespace: kc.Namespace},
					JSON:             `{"realm": "honest"}`,
				},
			}
			Expect(k8sClient.Create(ctx, kci)).To(Succeed())
			// One cleanup per object: a failed step does not leave the others.
			DeferCleanup(DeleteIfExist, ctx, kci)
			DeferCleanup(func() {
				if secret := GetImportSecret(ctx, kci); secret != nil {
					DeleteIfExist(ctx, secret)
				}
			})
			DeferCleanup(func() {
				if job := GetImportJob(ctx, kci); job != nil {
					DeleteIfExist(ctx, job)
				}
			})

			ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kc))
			FakeStatefulSetStatus(ctx, kc, true)
			SetKeycloakReady(ctx, client.ObjectKeyFromObject(kc), metav1.ConditionTrue)
			ReconcileKeycloakImport(ctx, kci)
			Expect(GetImportJob(ctx, kci)).NotTo(BeNil())
		})

		It("reports a running import Job as not ready", func() {
			ReconcileKeycloakImport(ctx, kci)
			Expect(kci.Status.IsReady()).To(BeFalse())
			Expect(importMsg()).To(Equal("Waiting for the import job to complete"))
		})

		It("reports a failed import Job as not ready, and keeps it after a pod spec change", func() {
			first := GetImportJob(ctx, kci)
			SetJobCondition(ctx, kci, batchv1.JobFailed)
			ReconcileKeycloakImport(ctx, kci)
			Expect(kci.Status.IsReady()).To(BeFalse())
			failed := "Import job " + first.Namespace + "/" + first.Name + " failed: delete it, or change the realm JSON or a substitution, to run it again"
			Expect(importMsg()).To(Equal(failed))

			changePodSpec()
			job := GetImportJob(ctx, kci)
			Expect(job.UID).To(Equal(first.UID))
			Expect(job.DeletionTimestamp).To(BeNil())
			Expect(importMsg()).To(Equal(failed))
		})

		It("rebuilds an unfinished import Job after a pod spec change, and only then", func() {
			By("the import pod waits for a Secret")
			first := GetImportJob(ctx, kci)
			first.Status.Active = 1
			first.Status.Ready = &[]int32{0}[0]
			Expect(k8sClient.Status().Update(ctx, first)).To(Succeed())

			By("the post-import rollout of another import annotates the pod template")
			sts := GetKeycloakStatefulSet(ctx, kc)
			sts.Spec.Template.Annotations = map[string]string{"other-import/other-ns": "1"}
			Expect(k8sClient.Update(ctx, sts)).To(Succeed())
			FakeStatefulSetStatus(ctx, kc, true)
			ReconcileKeycloakImport(ctx, kci)
			job := GetImportJob(ctx, kci)
			Expect(job.UID).To(Equal(first.UID))
			Expect(job.DeletionTimestamp).To(BeNil())
			Expect(importMsg()).To(Equal("Waiting for the import job to complete"))

			By("the team admin fixes the Keycloak CR")
			changePodSpec()
			Expect(kci.Status.IsReady()).To(BeFalse())
			Expect(importMsg()).To(Equal("Import job is outdated: rebuilding it from the new pod template"))
			Expect(GetImportJob(ctx, kci).DeletionTimestamp).NotTo(BeNil())

			By("the old Job is still being deleted")
			ReconcileKeycloakImport(ctx, kci)
			Expect(importMsg()).To(Equal("Waiting for the import job to be deleted"))

			By("the deletion completes")
			finishDeletion(first)
			ReconcileKeycloakImport(ctx, kci)
			job = GetImportJob(ctx, kci)
			Expect(job.UID).NotTo(Equal(first.UID))
			Expect(secretFiles(job.Spec.Template.Spec)).To(HaveKey("/etc/krb5.keytab"))
		})

		It("never deletes the Job of a same-name import from another namespace", func() {
			first := GetImportJob(ctx, kci)

			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(kc), kc)).To(Succeed())
			kc.Spec.RealmImportPolicy = &ssov1alpha1.RealmImportPolicy{AllowedNamespaces: []string{"rhbk-import"}}
			Expect(k8sClient.Update(ctx, kc)).To(Succeed())
			SetKeycloakReady(ctx, client.ObjectKeyFromObject(kc), metav1.ConditionTrue)

			twin := &ssov1alpha1.KeycloakImport{
				ObjectMeta: metav1.ObjectMeta{Name: kci.Name, Namespace: "rhbk-import"},
				Spec:       kci.Spec,
			}
			Expect(k8sClient.Create(ctx, twin)).To(Succeed())
			DeferCleanup(DeleteIfExist, ctx, twin)

			// The Job names collide (FIX.3), so the twin cannot create its Job.
			reconciler := &KeycloakImportReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(twin)})
			Expect(errors.IsAlreadyExists(err)).To(BeTrue(), "%v", err)

			job := GetImportJob(ctx, kci)
			Expect(job.UID).To(Equal(first.UID))
			Expect(job.DeletionTimestamp).To(BeNil())
		})

		It("keeps a completed import Job after a pod spec change", func() {
			first := GetImportJob(ctx, kci)
			SetJobCondition(ctx, kci, batchv1.JobComplete)

			changePodSpec()
			job := GetImportJob(ctx, kci)
			Expect(job.UID).To(Equal(first.UID))
			Expect(job.DeletionTimestamp).To(BeNil())
			Expect(importMsg()).To(Equal("Waiting for the RHBK instance to restart after the import"))

			By("another event comes before the Keycloak status shows the restart")
			result := ReconcileKeycloakImport(ctx, kci)
			Expect(kci.Status.IsReady()).To(BeFalse())
			Expect(importMsg()).To(Equal("RHBK instance not ready"))
			Expect(result.RequeueAfter).To(BeNumerically(">", 0), "the import must not depend on a Keycloak status event")

			By("the restarted pods are ready")
			FakeStatefulSetStatus(ctx, kc, true)
			ReconcileKeycloakImport(ctx, kci)
			Expect(kci.Status.IsReady()).To(BeTrue())
		})
	})
})
