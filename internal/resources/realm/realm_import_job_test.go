package realm

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestNeedsRebuild(t *testing.T) {
	newStatefulSet := func(image string) *appsv1.StatefulSet {
		return &appsv1.StatefulSet{Spec: appsv1.StatefulSetSpec{Template: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "rhbk", Image: image}}},
		}}}
	}
	built := newStatefulSet("rhbk:1")
	hash, err := podTemplateHash(built)
	if err != nil {
		t.Fatal(err)
	}

	changedSpec := newStatefulSet("rhbk:2")
	rolledOut := newStatefulSet("rhbk:1")
	rolledOut.Spec.Template.Annotations = map[string]string{"other-import/other-ns": "1"}
	zero, one := &[]int32{0}[0], &[]int32{1}[0]

	tests := []struct {
		name   string
		hashed bool
		sts    *appsv1.StatefulSet
		status batchv1.JobStatus
		want   bool
	}{
		{"pod waits for a Secret, spec changed", true, changedSpec, batchv1.JobStatus{Active: 1, Ready: zero}, true},
		{"no pod yet, spec changed", true, changedSpec, batchv1.JobStatus{}, true},
		{"pod waits, spec unchanged", true, built, batchv1.JobStatus{Active: 1, Ready: zero}, false},
		{"pod waits, only template annotations changed", true, rolledOut, batchv1.JobStatus{Active: 1, Ready: zero}, false},
		{"pod runs the import, spec changed", true, changedSpec, batchv1.JobStatus{Active: 1, Ready: one}, false},
		{"ready count unknown, pod active, spec changed", true, changedSpec, batchv1.JobStatus{Active: 1}, false},
		{"pod succeeded, Complete not set yet", true, changedSpec, batchv1.JobStatus{Succeeded: 1, Ready: zero}, false},
		{"built by an older operator", false, changedSpec, batchv1.JobStatus{Active: 1, Ready: zero}, false},
		{"pods ran and failed, Failed not set yet", true, changedSpec, batchv1.JobStatus{Failed: 2, Ready: zero,
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailureTarget, Status: corev1.ConditionTrue}}}, false},
		{"failed, spec changed", true, changedSpec, batchv1.JobStatus{Failed: 2, Ready: zero,
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}}, false},
		{"pod succeeded, not counted yet", true, changedSpec, batchv1.JobStatus{Ready: zero,
			UncountedTerminatedPods: &batchv1.UncountedTerminatedPods{Succeeded: []types.UID{"pod"}}}, false},
		{"pod failed, not counted yet", true, changedSpec, batchv1.JobStatus{Ready: zero,
			UncountedTerminatedPods: &batchv1.UncountedTerminatedPods{Failed: []types.UID{"pod"}}}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := &batchv1.Job{Status: tt.status}
			if tt.hashed {
				job.ObjectMeta = metav1.ObjectMeta{Annotations: map[string]string{podTemplateHashAnnotation: hash}}
			}
			got, err := NeedsRebuild(job, tt.sts)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("NeedsRebuild() = %v, want %v", got, tt.want)
			}
		})
	}
}
