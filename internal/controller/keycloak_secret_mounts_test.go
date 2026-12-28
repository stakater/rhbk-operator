package controller

import (
	"context"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	ssov1alpha1 "github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/resources/realm"
)

// mountedFile is the Secret key behind one file in the Keycloak container.
type mountedFile struct {
	Secret   string
	Key      string
	Mode     int32
	ReadOnly bool
}

// secretFiles maps each single-file Secret mount in the Keycloak container to
// the Secret key behind it.
func secretFiles(pod v1.PodSpec) map[string]mountedFile {
	volumes := map[string]*v1.SecretVolumeSource{}
	for _, v := range pod.Volumes {
		volumes[v.Name] = v.Secret
	}

	files := map[string]mountedFile{}
	for _, m := range pod.Containers[0].VolumeMounts {
		src := volumes[m.Name]
		if src == nil || m.SubPath == "" {
			continue
		}
		for _, item := range src.Items {
			if item.Path == m.SubPath {
				files[m.MountPath] = mountedFile{
					Secret:   src.SecretName,
					Key:      item.Key,
					Mode:     *src.DefaultMode,
					ReadOnly: m.ReadOnly,
				}
			}
		}
	}
	return files
}

var (
	keytab = ssov1alpha1.SecretMount{
		MountPath: "/etc/krb5.keytab",
		Secret:    ssov1alpha1.SecretKeyRef{Name: "rhbk-krb5-keytab", Key: "krb5.keytab"},
	}
	krb5Conf = ssov1alpha1.SecretMount{
		MountPath: "/etc/krb5.conf",
		Secret:    ssov1alpha1.SecretKeyRef{Name: "rhbk-krb5-conf", Key: "krb5.conf"},
	}
)

// newKeycloak is a minimal Keycloak CR in the rhbk-instance namespace.
func newKeycloak(name string, mounts ...ssov1alpha1.SecretMount) *ssov1alpha1.Keycloak {
	return &ssov1alpha1.Keycloak{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "rhbk-instance"},
		Spec: ssov1alpha1.KeycloakSpec{
			Instances: &[]int32{1}[0],
			Database: &ssov1alpha1.PostgresDatabase{
				Host: ssov1alpha1.SecretOption{Value: "db"},
				Port: ssov1alpha1.SecretOption{Value: "5432"},
				User: ssov1alpha1.SecretOption{Value: "rhbk"},
				Password: ssov1alpha1.SecretOption{Secret: &v1.SecretKeySelector{
					LocalObjectReference: v1.LocalObjectReference{Name: "db"},
					Key:                  "password",
				}},
			},
			SecretMounts: mounts,
		},
	}
}

var _ = Describe("Keycloak secret mounts", func() {
	ctx := context.Background()

	create := func(kc *ssov1alpha1.Keycloak) {
		Expect(k8sClient.Create(ctx, kc)).To(Succeed())
		DeferCleanup(DeleteIfExist, ctx, kc)
	}

	podOf := func(kc *ssov1alpha1.Keycloak) v1.PodSpec {
		ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kc))
		return GetKeycloakStatefulSet(ctx, kc).Spec.Template.Spec
	}

	at := func(mountPath string) []ssov1alpha1.SecretMount {
		return []ssov1alpha1.SecretMount{{MountPath: mountPath, Secret: keytab.Secret}}
	}

	DescribeTable("renders secretMounts as read-only files in the Keycloak container",
		func(name string, mounts []ssov1alpha1.SecretMount, want map[string]mountedFile) {
			kc := newKeycloak(name, mounts...)
			create(kc)
			Expect(secretFiles(podOf(kc))).To(Equal(want))

			// The realm import Job copies the pod template, so it gets the same files.
			job, err := realm.Build(&ssov1alpha1.KeycloakImport{}, GetKeycloakStatefulSet(ctx, kc), "", false)
			Expect(err).NotTo(HaveOccurred())
			Expect(secretFiles(job.Spec.Template.Spec)).To(Equal(want))
		},
		Entry("no entries", "sm-none", []ssov1alpha1.SecretMount(nil), map[string]mountedFile{}),
		Entry("a keytab and a krb5.conf", "sm-two", []ssov1alpha1.SecretMount{keytab, krb5Conf}, map[string]mountedFile{
			"/etc/krb5.keytab": {Secret: "rhbk-krb5-keytab", Key: "krb5.keytab", Mode: 0o440, ReadOnly: true},
			"/etc/krb5.conf":   {Secret: "rhbk-krb5-conf", Key: "krb5.conf", Mode: 0o440, ReadOnly: true},
		}),
	)

	// The API server accepts a duplicate mountPath in a StatefulSet template,
	// so a collision with an operator mount must fail at admission. The test
	// takes the paths from the realm import Job, which copies the StatefulSet
	// template and adds its own mount, so a new unconditional operator mount
	// cannot slip past the CEL rule.
	It("rejects every path the operator mounts", func() {
		kc := newKeycloak("sm-operator")
		create(kc)
		ReconcileKeycloak(ctx, client.ObjectKeyFromObject(kc))
		job, err := realm.Build(&ssov1alpha1.KeycloakImport{}, GetKeycloakStatefulSet(ctx, kc), "", false)
		Expect(err).NotTo(HaveOccurred())

		for _, m := range job.Spec.Template.Spec.Containers[0].VolumeMounts {
			// The kubelet makes a relative mountPath absolute from "/".
			err := k8sClient.Create(ctx, newKeycloak("sm-operator-path", at(path.Join("/", m.MountPath))...), client.DryRunAll)
			Expect(err).To(MatchError(ContainSubstring("reserved mount")), m.MountPath)
		}
	})

	DescribeTable("rejects invalid secretMounts at admission",
		func(name string, mounts []ssov1alpha1.SecretMount, wantErr string) {
			err := k8sClient.Create(ctx, newKeycloak(name, mounts...))
			Expect(errors.IsInvalid(err)).To(BeTrue(), "expected Invalid, got: %v", err)
			Expect(err.Error()).To(ContainSubstring(wantErr))
		},
		Entry("a relative path", "sm-relative", at("etc/krb5.keytab"), "spec.secretMounts[0].mountPath"),
		Entry("an empty segment", "sm-empty-segment", at("/mnt//certificates"), "spec.secretMounts[0].mountPath"),
		Entry("a '..' segment", "sm-dotdot", at("/etc/../mnt/certificates"), "spec.secretMounts[0].mountPath"),
		Entry("a path under an operator mount", "sm-under", at("/opt/keycloak/providers/x.jar"), "reserved mount"),
		Entry("a path above an operator mount", "sm-above", at("/opt/keycloak"), "reserved mount"),
		Entry("the service account directory", "sm-sa", at("/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"), "reserved mount"),
		// /var/run is a symlink to /run in the Keycloak image.
		Entry("the service account directory through /run", "sm-sa-run", at("/run/secrets/kubernetes.io/serviceaccount/ca.crt"), "reserved mount"),
		Entry("a path under another entry", "sm-nested", []ssov1alpha1.SecretMount{
			{MountPath: "/etc/krb5", Secret: keytab.Secret},
			{MountPath: "/etc/krb5/keytab", Secret: krb5Conf.Secret},
		}, "a mountPath must not be under another mountPath"),
		Entry("a duplicate mountPath", "sm-duplicate", []ssov1alpha1.SecretMount{keytab, {
			MountPath: keytab.MountPath,
			Secret:    krb5Conf.Secret,
		}}, "Duplicate value"),
		Entry("an empty Secret name", "sm-no-name", []ssov1alpha1.SecretMount{{
			MountPath: keytab.MountPath,
			Secret:    ssov1alpha1.SecretKeyRef{Key: "krb5.keytab"},
		}}, "spec.secretMounts[0].secret.name"),
		Entry("a key that is not a Secret key", "sm-bad-key", []ssov1alpha1.SecretMount{{
			MountPath: keytab.MountPath,
			Secret:    ssov1alpha1.SecretKeyRef{Name: "rhbk-krb5-keytab", Key: "../krb5.keytab"},
		}}, "spec.secretMounts[0].secret.key"),
	)

	It("accepts paths that only share a prefix with an operator mount or another entry", func() {
		create(newKeycloak("sm-prefix", at("/opt/keycloak/providers-conf/krb5.keytab")...))
		create(newKeycloak("sm-sibling",
			ssov1alpha1.SecretMount{MountPath: "/etc/krb5", Secret: keytab.Secret},
			ssov1alpha1.SecretMount{MountPath: "/etc/krb5.keytab", Secret: krb5Conf.Secret}))
	})
})
