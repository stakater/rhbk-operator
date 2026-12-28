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
	"fmt"
	"time"

	"github.com/go-logr/logr"
	v1 "k8s.io/api/apps/v1"
	v14 "k8s.io/api/batch/v1"
	v13 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	v12 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ssov1alpha1 "github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/constants"
	"github.com/stakater/rhbk-operator/internal/resources"
	"github.com/stakater/rhbk-operator/internal/resources/realm"
	"github.com/stakater/rhbk-operator/internal/resources/rhbk"
)

const RealmImportFinalizer = "rhbk.stakater.com/finalizer"

// instanceReadyPollInterval is how often an import checks again while the
// RHBK StatefulSet is not ready.
const instanceReadyPollInterval = 15 * time.Second

// KeycloakImportReconciler reconciles a KeycloakImport object
type KeycloakImportReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	logger logr.Logger
}

// Verbs are the audited minimum — see docs/planning/sec-5-narrow-clusterrole.md
// and the pinning test in rbac_policy_test.go before widening any of them.
// The cluster-wide secrets grant is the documented trust boundary (OPERATOR.md).
//+kubebuilder:rbac:groups=sso.stakater.com,resources=keycloakimports,verbs=get;list;watch;update
//+kubebuilder:rbac:groups=sso.stakater.com,resources=keycloakimports/status,verbs=get;update
//+kubebuilder:rbac:groups=sso.stakater.com,resources=keycloakimports/finalizers,verbs=update
//+kubebuilder:rbac:groups=sso.stakater.com,resources=keycloaks,verbs=get;list;watch
//+kubebuilder:rbac:groups=sso.stakater.com,resources=keycloaks/status,verbs=get
//+kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;delete
//+kubebuilder:rbac:groups=core,resources=secrets,verbs=get;list;watch;create;update;delete
//+kubebuilder:rbac:groups=apps,resources=statefulsets,verbs=get;list;watch;update

func (r *KeycloakImportReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	r.logger = log.FromContext(ctx)
	r.logger.Info("reconciling...")

	cr := &ssov1alpha1.KeycloakImport{}
	err := r.Get(ctx, req.NamespacedName, cr)

	if errors.IsNotFound(err) {
		return ctrl.Result{}, nil
	} else if client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, err
	}

	// Handle Deletion
	if !cr.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(cr, RealmImportFinalizer) {
			return ctrl.Result{}, nil
		}

		err = r.cleanupExternalResources(ctx, cr)
		if err != nil {
			return ctrl.Result{}, err
		}

		controllerutil.RemoveFinalizer(cr, RealmImportFinalizer)
		if err = r.Client.Update(ctx, cr); err != nil {
			return ctrl.Result{}, err
		}

	}

	// Add Finalizer if not present
	if !controllerutil.ContainsFinalizer(cr, RealmImportFinalizer) {
		controllerutil.AddFinalizer(cr, RealmImportFinalizer)
		if err = r.Client.Update(ctx, cr); err != nil {
			return ctrl.Result{}, err
		}
	}

	keycloak := &ssov1alpha1.Keycloak{}
	err = r.Get(ctx, client.ObjectKey{
		Namespace: cr.Spec.KeycloakInstance.Namespace,
		Name:      cr.Spec.KeycloakInstance.Name,
	}, keycloak)

	if err != nil {
		return r.HandleError(ctx, cr, err, "Failed to fetch RHBK instance")
	}

	// Tenant isolation (SEC.1): only the target instance's owner can allow
	// imports from other namespaces, via spec.realmImportPolicy.
	if !keycloak.AllowsImportFrom(cr.Namespace) {
		return r.HandleError(ctx, cr, nil, fmt.Sprintf(
			"cross-namespace import denied: Keycloak instance %s/%s does not allow imports from namespace %s; "+
				"the instance owner must list it in spec.realmImportPolicy.allowedNamespaces",
			keycloak.Namespace, keycloak.Name, cr.Namespace))
	}

	// Don't do anything if rhbk instance is not ready
	if !keycloak.Status.Conditions.IsReady() {
		return r.HandleError(ctx, cr, err, "RHBK instance not ready")
	}

	statefulSet := &v1.StatefulSet{}
	err = r.Get(ctx, client.ObjectKey{
		Name:      rhbk.GetStatefulSetName(keycloak),
		Namespace: keycloak.Namespace,
	}, statefulSet)

	if err != nil {
		return r.HandleError(ctx, cr, err, "RHBK deployment not ready")
	}

	// The Keycloak status lags behind its StatefulSet, e.g. right after the
	// post-import rollout below. The Keycloak status change that follows
	// normally wakes us; the requeue covers a missed event.
	if !resources.IsStatefulSetReady(statefulSet) {
		if _, err = r.HandleError(ctx, cr, nil, "RHBK instance not ready"); err != nil {
			return ctrl.Result{}, err
		}

		return ctrl.Result{RequeueAfter: instanceReadyPollInterval}, nil
	}

	importSecret := &realm.ImportRealmSecret{
		ImportCR: cr,
		Scheme:   r.Scheme,
	}
	err = importSecret.CreateOrUpdate(ctx, r.Client)
	if err != nil {
		return r.HandleError(ctx, cr, err, "Realm secret not ready")
	}

	// Owner name and namespace: an import never touches the Job of a
	// same-name import from another namespace (tenant isolation).
	jobs, err := realm.GetImportJobs(ctx, r.Client, cr)
	if err != nil {
		return r.HandleError(ctx, cr, err, "Failed to fetch import job")
	}

	var found *v14.Job
	for _, job := range jobs.Items {
		if job.Labels[realm.GetImportJobAnnotation(cr)] == importSecret.Resource.ResourceVersion {
			found = &job
			break
		} else {
			err = r.Delete(ctx, &job, client.PropagationPolicy(v12.DeletePropagationForeground))
			if err != nil {
				return r.HandleError(ctx, cr, err, "Failed to delete old job")
			}
		}
	}

	// If no job found create job and wait for next reconcile when job is completed
	if found == nil {
		found, err = realm.Build(cr, statefulSet, importSecret.Resource.ResourceVersion)
		if err != nil {
			return r.HandleError(ctx, cr, err, "Failed to build import job")
		}

		err = r.Create(ctx, found)
		if err != nil {
			return ctrl.Result{Requeue: true}, err
		}
	}

	if !resources.IsJobCompleted(found) {
		return r.handleUnfinishedJob(ctx, cr, found, statefulSet)
	}

	if !resources.MatchSet(statefulSet.Spec.Template.Annotations, map[string]string{
		realm.GetImportJobAnnotation(cr): importSecret.Resource.ResourceVersion,
	}) {
		err = r.rolloutChanges(ctx, cr, statefulSet, importSecret.Resource.ResourceVersion)
		if err != nil {
			return ctrl.Result{Requeue: true}, err
		}

		// The restarted pods serve the imported realm.
		return r.HandleError(ctx, cr, nil, "Waiting for the RHBK instance to restart after the import")
	}

	return r.HandleSuccess(ctx, cr)
}

// handleUnfinishedJob keeps the status False until the import Job completes,
// and replaces a Job that waits on an outdated pod spec. Only a person
// reruns a failed import: by deleting the Job, or by changing the realm JSON
// or a substitution (a new import Secret revision).
func (r *KeycloakImportReconciler) handleUnfinishedJob(ctx context.Context, cr *ssov1alpha1.KeycloakImport, job *v14.Job, statefulSet *v1.StatefulSet) (ctrl.Result, error) {
	if !job.DeletionTimestamp.IsZero() {
		return r.HandleError(ctx, cr, nil, "Waiting for the import job to be deleted")
	}

	if resources.IsJobFailed(job) {
		return r.HandleError(ctx, cr, nil, fmt.Sprintf("Import job %s/%s failed: delete it, or change the realm JSON or a substitution, to run it again", job.Namespace, job.Name))
	}

	rebuild, err := realm.NeedsRebuild(job, statefulSet)
	if err != nil {
		return r.HandleError(ctx, cr, err, "Failed to compare the import job with the pod template")
	}

	if rebuild {
		// The Job watch passes the delete event, which builds the new Job.
		err = r.Delete(ctx, job, client.PropagationPolicy(v12.DeletePropagationForeground))
		if client.IgnoreNotFound(err) != nil {
			// Returned, not only shown, so that controller-runtime retries it.
			if _, statusErr := r.HandleError(ctx, cr, err, "Failed to delete outdated import job"); statusErr != nil {
				return ctrl.Result{}, statusErr
			}

			return ctrl.Result{}, err
		}

		return r.HandleError(ctx, cr, nil, "Import job is outdated: rebuilding it from the new pod template")
	}

	return r.HandleError(ctx, cr, nil, "Waiting for the import job to complete")
}

func (r *KeycloakImportReconciler) rolloutChanges(ctx context.Context, kci *ssov1alpha1.KeycloakImport, statefulSet *v1.StatefulSet, version string) error {
	if statefulSet.Spec.Template.Annotations == nil {
		statefulSet.Spec.Template.Annotations = make(map[string]string)
	}

	statefulSet.Spec.Template.Annotations[realm.GetImportJobAnnotation(kci)] = version

	return r.Update(ctx, statefulSet)
}

func (r *KeycloakImportReconciler) cleanupExternalResources(ctx context.Context, cr *ssov1alpha1.KeycloakImport) error {
	// Remove jobs
	jobs, err := realm.GetImportJobs(ctx, r.Client, cr)
	if err != nil {
		return err
	}

	for _, job := range jobs.Items {
		err = r.Delete(ctx, &job, []client.DeleteOption{
			client.PropagationPolicy(v12.DeletePropagationForeground),
		}...)
		if err != nil {
			return err
		}
	}

	// Remove secrets
	secrets, err := realm.GetImportSecrets(ctx, r.Client, cr)

	if err != nil {
		return err
	}

	for _, s := range secrets.Items {
		err = r.Delete(ctx, &s)
		if err != nil {
			return err
		}
	}

	return nil
}

func (r *KeycloakImportReconciler) HandleError(ctx context.Context, cr *ssov1alpha1.KeycloakImport, err error, msg string) (ctrl.Result, error) {
	if err != nil {
		cr.Status.Conditions.SetReady(v12.ConditionFalse, fmt.Sprintf("%s. %s", msg, err.Error()))
	} else {
		cr.Status.Conditions.SetReady(v12.ConditionFalse, msg)
	}

	return ctrl.Result{}, r.Status().Update(ctx, cr)
}

func (r *KeycloakImportReconciler) HandleSuccess(ctx context.Context, cr *ssov1alpha1.KeycloakImport) (ctrl.Result, error) {
	cr.Status.Conditions.SetReady(v12.ConditionTrue)
	return ctrl.Result{}, r.Status().Update(ctx, cr)
}

// SetupWithManager sets up the controller with the Manager.
func (r *KeycloakImportReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&ssov1alpha1.KeycloakImport{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&v14.Job{}, handler.EnqueueRequestsFromMapFunc(r.handleJobChanged), builder.WithPredicates(predicate.Funcs{
			CreateFunc: func(e event.TypedCreateEvent[client.Object]) bool {
				return false
			},
			DeleteFunc: unfinishedJobDeleted,
			UpdateFunc: jobFinishedChanged,
		})).
		Watches(&ssov1alpha1.Keycloak{}, handler.EnqueueRequestsFromMapFunc(r.handleRHBKChanged)).
		Watches(&v13.Secret{}, handler.EnqueueRequestsFromMapFunc(r.handleSecretChanged)).
		Complete(r)
}

// jobFinishedChanged passes a Job update when the Job completes or fails, so
// the status shows the result.
func jobFinishedChanged(e event.TypedUpdateEvent[client.Object]) bool {
	old, current := e.ObjectOld.(*v14.Job), e.ObjectNew.(*v14.Job)
	return isImportJob(current) && resources.IsJobFinished(old) != resources.IsJobFinished(current)
}

// unfinishedJobDeleted passes the delete of a Job that did not complete, so a
// new Job replaces it. The delete of a completed Job does not start a new
// import by itself; the next reconcile for another reason does, as before.
func unfinishedJobDeleted(e event.TypedDeleteEvent[client.Object]) bool {
	job := e.Object.(*v14.Job)
	return isImportJob(job) && !resources.IsJobCompleted(job)
}

// isImportJob keeps the Job watch to the Jobs this operator builds: the cache
// holds every Job in the cluster.
func isImportJob(job *v14.Job) bool {
	_, ok := job.Labels[constants.RHBKImportOwnerLabel]
	return ok
}

func (r *KeycloakImportReconciler) handleSecretChanged(ctx context.Context, object client.Object) []reconcile.Request {
	secret := object.(*v13.Secret)
	imports := &ssov1alpha1.KeycloakImportList{}
	err := r.List(ctx, imports)
	if err != nil {
		r.logger.Error(err, "unable to list RHBK instances")
		return nil
	}

	var requests []reconcile.Request
	for _, cr := range imports.Items {
		if resources.MatchSet(secret.GetLabels(), map[string]string{
			constants.RHBKImportOwnerLabel: cr.Name,
		}) || cr.Spec.HasSecretReference(secret.Name) {
			requests = append(requests, reconcile.Request{
				NamespacedName: client.ObjectKey{
					Namespace: cr.Namespace,
					Name:      cr.Name,
				},
			})
		}
	}

	return requests
}

func (r *KeycloakImportReconciler) handleRHBKChanged(ctx context.Context, object client.Object) []reconcile.Request {
	rhbk := object.(*ssov1alpha1.Keycloak)
	imports := &ssov1alpha1.KeycloakImportList{}
	err := r.List(ctx, imports)
	if err != nil {
		r.logger.Error(err, "unable to list realm import instances")
		return nil
	}

	var requests []reconcile.Request
	for _, cr := range imports.Items {
		if cr.Spec.KeycloakInstance.Name == rhbk.Name && cr.Spec.KeycloakInstance.Namespace == rhbk.Namespace {
			requests = append(requests, reconcile.Request{
				NamespacedName: client.ObjectKey{
					Namespace: cr.Namespace,
					Name:      cr.Name,
				},
			})
		}
	}

	return requests
}

func (r *KeycloakImportReconciler) handleJobChanged(ctx context.Context, object client.Object) []reconcile.Request {
	job := object.(*v14.Job)
	imports := &ssov1alpha1.KeycloakImportList{}
	err := r.List(ctx, imports)
	if err != nil {
		r.logger.Error(err, "unable to list realm import instances")
		return nil
	}

	var requests []reconcile.Request
	for _, cr := range imports.Items {
		if resources.MatchSet(job.Labels, resources.GetOwnerLabels(cr.Name, cr.Namespace)) {
			requests = append(requests, reconcile.Request{
				NamespacedName: client.ObjectKey{
					Namespace: cr.Namespace,
					Name:      cr.Name,
				},
			})
		}
	}

	return requests
}
