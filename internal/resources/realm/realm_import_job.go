package realm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/stakater/rhbk-operator/internal/resources"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	v1 "k8s.io/api/apps/v1"
	v12 "k8s.io/api/batch/v1"
	v14 "k8s.io/api/core/v1"
	v13 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func GetImportJobName(cr *v1alpha1.KeycloakImport) string {
	return fmt.Sprintf("%s-import", cr.Name)
}

func GetImportJobSecretVolumeName(cr *v1alpha1.KeycloakImport) string {
	return GetImportJobSecretName(cr) + "-volume"
}

func GetRealmMountPath(cr *v1alpha1.KeycloakImport) string {
	return fmt.Sprintf("/mnt/realm-import/%s-realm.json", cr.Name)
}

func GetImportJobAnnotation(cr *v1alpha1.KeycloakImport) string {
	return fmt.Sprintf("%s/%s", cr.Name, cr.Namespace)
}

type RealmImportJob struct {
	KeycloakImport *v1alpha1.KeycloakImport
	StatefulSet    *v1.StatefulSet
}

// podTemplateHashAnnotation holds a hash of the StatefulSet pod spec that an
// import Job copies.
const podTemplateHashAnnotation = "realm.stakater.com/pod-template-hash"

// podTemplateHash leaves out the template metadata: the post-import rollout
// and `oc rollout restart` change only annotations there.
func podTemplateHash(sts *v1.StatefulSet) (string, error) {
	spec, err := json.Marshal(sts.Spec.Template.Spec)
	if err != nil {
		return "", err
	}

	hash, err := resources.GetHash(string(spec))
	if err != nil {
		return "", err
	}

	return strconv.FormatUint(uint64(hash), 10), nil
}

// NeedsRebuild reports whether an import Job waits on a pod spec that changed
// after the Job was built, e.g. for a Secret that the team admin has since
// corrected. A Job whose pod is ready or has ended has started: it is left to
// finish, and only a person reruns a failed import. An ended pod is counted in
// succeeded or failed, or first listed in uncountedTerminatedPods. Active also
// counts a pod stuck in ContainerCreating, but the import container has no
// probes, so a ready pod runs the import. Where the cluster does not report
// the ready count, an active pod counts as started. A Job from an older
// operator has no hash and is kept.
func NeedsRebuild(job *v12.Job, sts *v1.StatefulSet) (bool, error) {
	built, ok := job.Annotations[podTemplateHashAnnotation]
	running := job.Status.Active > 0
	if job.Status.Ready != nil {
		running = *job.Status.Ready > 0
	}
	ended := job.Status.Succeeded > 0 || job.Status.Failed > 0
	if uncounted := job.Status.UncountedTerminatedPods; uncounted != nil {
		ended = ended || len(uncounted.Succeeded) > 0 || len(uncounted.Failed) > 0
	}
	if !ok || running || ended {
		return false, nil
	}

	current, err := podTemplateHash(sts)
	if err != nil {
		return false, err
	}

	return built != current, nil
}

func Build(cr *v1alpha1.KeycloakImport, sts *v1.StatefulSet, revision string, verbose bool) (*v12.Job, error) {
	hash, err := podTemplateHash(sts)
	if err != nil {
		return nil, err
	}

	ownerLabels := resources.GetOwnerLabels(cr.Name, cr.Namespace)
	ownerLabels[GetImportJobAnnotation(cr)] = revision
	resources.DecorateDefaultLabels(ownerLabels)

	template := sts.Spec.Template.DeepCopy()
	template.Labels = ownerLabels
	kcContainer := &template.Spec.Containers[0]

	toModify := map[string]string{
		"KC_CACHE":          "local",
		"KC_HEALTH_ENABLED": "false",
		"KC_CACHE_STACK":    "",
	}

	// Setup ENVs for a job
	var next []v14.EnvVar
	for _, v := range kcContainer.Env {
		if n, ok := toModify[v.Name]; ok {
			if n == "" {
				continue
			}

			next = append(next, v14.EnvVar{
				Name:  v.Name,
				Value: n,
			})
		} else {
			next = append(next, v)
		}
	}

	// Setup volume for mounting realm JSON
	template.Spec.Volumes = append(template.Spec.Volumes, v14.Volume{
		Name: GetImportJobSecretVolumeName(cr),
		VolumeSource: v14.VolumeSource{
			Secret: &v14.SecretVolumeSource{
				SecretName: GetImportJobSecretName(cr),
			},
		},
	})

	kcContainer.VolumeMounts = append(kcContainer.VolumeMounts, v14.VolumeMount{
		Name:      GetImportJobSecretVolumeName(cr),
		ReadOnly:  true,
		MountPath: "/mnt/realm-import",
	})

	kcContainer.Env = next

	// Remove probes
	kcContainer.ReadinessProbe = nil
	kcContainer.LivenessProbe = nil
	kcContainer.StartupProbe = nil

	cmd := []string{
		"/bin/bash",
	}

	// --verbose follows the target instance's spec.verbose (SEC.9).
	verboseFlag := ""
	if verbose {
		verboseFlag = " --verbose"
	}
	buildProviders := fmt.Sprintf("/opt/keycloak/bin/kc.sh%s build && ", verboseFlag)
	args := []string{
		"-c",
		fmt.Sprintf(`%s/opt/keycloak/bin/kc.sh%s import --optimized --file='%s' --override=%t`,
			buildProviders,
			verboseFlag,
			GetRealmMountPath(cr),
			cr.Spec.OverrideIfExists),
	}

	kcContainer.Command = cmd
	kcContainer.Args = args

	template.Spec.RestartPolicy = v14.RestartPolicyNever
	job := &v12.Job{
		ObjectMeta: v13.ObjectMeta{
			Name:        GetImportJobName(cr),
			Namespace:   sts.Namespace,
			Labels:      ownerLabels,
			Annotations: map[string]string{podTemplateHashAnnotation: hash},
		},
		Spec: v12.JobSpec{
			Template:     *template,
			BackoffLimit: &[]int32{1}[0],
		},
	}

	return job, nil
}

func GetImportJobs(ctx context.Context, kc client.Client, kci *v1alpha1.KeycloakImport) (*v12.JobList, error) {
	kcNamespace := kci.Spec.KeycloakInstance.Namespace
	ownerLabels := labels.SelectorFromSet(resources.GetOwnerLabels(kci.Name, kci.Namespace))

	jobs := &v12.JobList{}
	err := kc.List(ctx, jobs, client.InNamespace(kcNamespace), client.MatchingLabelsSelector{
		Selector: ownerLabels,
	})

	if err != nil {
		return nil, err
	}

	return jobs, nil
}
