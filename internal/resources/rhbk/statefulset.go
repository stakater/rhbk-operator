package rhbk

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	v1 "k8s.io/api/apps/v1"
	v12 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/constants"
	"github.com/stakater/rhbk-operator/internal/resources"
	"github.com/stakater/rhbk-operator/internal/resources/realm"
)

type RHBKStatefulSet struct {
	Keycloak *v1alpha1.Keycloak
	HostName string
	Scheme   *runtime.Scheme
	Resource *v1.StatefulSet
	Sizing   []*v1alpha1.RealmSizing
}

func GetStatefulSetName(cr *v1alpha1.Keycloak) string {
	return cr.Name
}

const rhbkImageRepo = "registry.redhat.io/rhbk/keycloak-rhel9"

// ImageReference resolves spec.version into an image reference and pull
// policy (SEC.6 / issue #9). A version carrying a sha256 digest pins the
// exact bytes, so IfNotPresent is deterministic; a mutable tag keeps
// PullAlways and the digest form is the documented production
// recommendation.
func ImageReference(version string) (string, v12.PullPolicy) {
	switch {
	case strings.HasPrefix(version, "sha256:"):
		return fmt.Sprintf("%s@%s", rhbkImageRepo, version), v12.PullIfNotPresent
	case strings.Contains(version, "@sha256:"):
		return fmt.Sprintf("%s:%s", rhbkImageRepo, version), v12.PullIfNotPresent
	default:
		return fmt.Sprintf("%s:%s", rhbkImageRepo, version), v12.PullAlways
	}
}

func getENV(name string, selector v1alpha1.SecretOption) v12.EnvVar {
	env := v12.EnvVar{
		Name: name,
	}

	if selector.Secret != nil {
		env.ValueFrom = &v12.EnvVarSource{
			SecretKeyRef: selector.Secret,
		}
	} else {
		env.Value = selector.Value
	}

	return env
}

func (ks *RHBKStatefulSet) DecorateENV(vars []v12.EnvVar) []v12.EnvVar {
	if ks.Keycloak.Spec.Database != nil {
		vars = append(vars, []v12.EnvVar{
			{
				Name:  "KC_DB",
				Value: "postgres",
			},
			getENV("KC_DB_USERNAME", ks.Keycloak.Spec.Database.User),
			getENV("KC_DB_PASSWORD", ks.Keycloak.Spec.Database.Password),
			getENV("KC_DB_URL_HOST", ks.Keycloak.Spec.Database.Host),
			getENV("KC_DB_URL_PORT", ks.Keycloak.Spec.Database.Port),
			{
				Name:  "KC_DB_POOL_INITIAL_SIZE",
				Value: "30",
			},
			{
				Name:  "KC_DB_POOL_MIN_SIZE",
				Value: "30",
			},
			{
				Name:  "KC_DB_POOL_MAX_SIZE",
				Value: "30",
			},
		}...)
	}

	if ks.Keycloak.Spec.NetworkConfig != nil && ks.Keycloak.Spec.NetworkConfig.Proxy {
		vars = append(vars, []v12.EnvVar{
			{
				Name:  "KC_HOSTNAME_STRICT",
				Value: strconv.FormatBool(false),
			},
			{
				Name:  "KC_PROXY_HEADERS",
				Value: "xforwarded",
			},
		}...)
	} else {
		vars = append(vars, []v12.EnvVar{
			{
				Name:  "KC_HOSTNAME_STRICT",
				Value: strconv.FormatBool(true),
			},
			{
				Name:  "KC_HTTP_ENABLED",
				Value: strconv.FormatBool(false),
			},
			{
				Name:  "KC_PROXY_HEADERS",
				Value: "xforwarded",
			},
		}...)
	}

	if len(ks.Keycloak.Spec.AdditionalOptions) > 0 {
		for _, env := range ks.Keycloak.Spec.AdditionalOptions {
			replacement := v12.EnvVar{
				Name: env.Name,
			}

			if env.Value != nil {
				replacement.Value = *env.Value
			} else if env.Secret != nil {
				replacement.ValueFrom = &v12.EnvVarSource{
					SecretKeyRef: env.Secret,
				}
			}

			vars = resources.AddOrReplaceEnv(replacement, vars)
		}
	}

	return vars
}

func (ks *RHBKStatefulSet) DecorateVolume(vl []v12.Volume) []v12.Volume {
	if ks.Keycloak.Spec.TrustedCABundles != nil {
		vl = append(vl, v12.Volume{
			Name: constants.TrustedCaVolume,
			VolumeSource: v12.VolumeSource{
				ConfigMap: &v12.ConfigMapVolumeSource{
					LocalObjectReference: *ks.Keycloak.Spec.TrustedCABundles,
					Optional:             &[]bool{true}[0],
					DefaultMode:          &[]int32{420}[0],
				},
			},
		})
	} else {
		vl = append(vl, v12.Volume{
			Name: constants.TrustedCaVolume,
			VolumeSource: v12.VolumeSource{
				EmptyDir: &v12.EmptyDirVolumeSource{},
			},
		})
	}

	// Group-read only: the Keycloak image runs with GID 0, and on OpenShift
	// the restricted-v2 SCC also sets an fsGroup that owns the file.
	for i, m := range ks.Keycloak.Spec.SecretMounts {
		vl = append(vl, v12.Volume{
			Name: secretMountVolumeName(i),
			VolumeSource: v12.VolumeSource{
				Secret: &v12.SecretVolumeSource{
					SecretName: m.Secret.Name,
					// One item, not the whole Secret: a missing key fails the
					// mount, where subPath alone would mount an empty directory.
					Items:       []v12.KeyToPath{{Key: m.Secret.Key, Path: m.Secret.Key}},
					DefaultMode: &[]int32{0o440}[0],
				},
			},
		})
	}

	return vl
}

func (ks *RHBKStatefulSet) DecorateVolumeMounts(mounts []v12.VolumeMount) []v12.VolumeMount {
	// subPath puts one file at mountPath without hiding the rest of its
	// directory (e.g. /etc).
	for i, m := range ks.Keycloak.Spec.SecretMounts {
		mounts = append(mounts, v12.VolumeMount{
			Name:      secretMountVolumeName(i),
			MountPath: m.MountPath,
			SubPath:   m.Secret.Key,
			ReadOnly:  true,
		})
	}

	return mounts
}

func secretMountVolumeName(i int) string {
	return fmt.Sprintf("secret-mount-%d", i)
}

func (ks *RHBKStatefulSet) decorateSizing() v12.ResourceRequirements {
	if ks.Keycloak.Spec.Sizing == nil {
		return v12.ResourceRequirements{
			Requests: v12.ResourceList{
				v12.ResourceMemory: resource.MustParse("1700Mi"),
			},
			Limits: v12.ResourceList{
				v12.ResourceMemory: resource.MustParse("2Gi"),
			},
		}
	}

	return ks.Keycloak.Spec.Sizing.CalculateResourceLimits(ks.Keycloak.Spec.Instances)
}

// kcArgs builds the Keycloak launch arguments; --verbose is opt-in via
// spec.verbose (SEC.9 / issue #13).
func kcArgs(cr *v1alpha1.Keycloak) []string {
	args := []string{
		fmt.Sprintf("-Djgroups.dns.query=%s.%s", GetDiscoverySvcName(cr), cr.Namespace),
	}
	if cr.Spec.Verbose {
		args = append(args, "--verbose")
	}
	return append(args, "start")
}

func (ks *RHBKStatefulSet) Build() error {
	defaultLabels := map[string]string{}
	resources.DecorateDefaultLabels(defaultLabels)

	image, pullPolicy := ImageReference(ks.Keycloak.Spec.Version)

	ks.Resource.Labels = defaultLabels
	ks.Resource.Spec = v1.StatefulSetSpec{
		Replicas: ks.Keycloak.Spec.Instances,
		Selector: &metav1.LabelSelector{
			MatchLabels: defaultLabels,
		},
		UpdateStrategy: v1.StatefulSetUpdateStrategy{
			Type: v1.RollingUpdateStatefulSetStrategyType,
			RollingUpdate: &v1.RollingUpdateStatefulSetStrategy{
				Partition: &[]int32{0}[0],
			},
		},
		RevisionHistoryLimit: &[]int32{10}[0],
		MinReadySeconds:      0,
		PersistentVolumeClaimRetentionPolicy: &v1.StatefulSetPersistentVolumeClaimRetentionPolicy{
			WhenDeleted: v1.RetainPersistentVolumeClaimRetentionPolicyType,
			WhenScaled:  v1.RetainPersistentVolumeClaimRetentionPolicyType,
		},
		Template: v12.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{
				Labels:      defaultLabels,
				Annotations: ks.Resource.Spec.Template.Annotations,
			},
			Spec: v12.PodSpec{
				SecurityContext: resources.RestrictedPodSecurityContext(),
				InitContainers:  realm.GetInitContainer(ks.Keycloak),
				Containers: []v12.Container{
					{
						Name:            constants.RHBKContainerName,
						Image:           image,
						ImagePullPolicy: pullPolicy,
						SecurityContext: resources.RestrictedContainerSecurityContext(),
						Args:            kcArgs(ks.Keycloak),
						Ports: []v12.ContainerPort{
							{
								Name:          "https",
								ContainerPort: HttpsPort,
								Protocol:      v12.ProtocolTCP,
							},
							{
								Name:          "http",
								ContainerPort: ManagementPort,
								Protocol:      v12.ProtocolTCP,
							},
						},
						Env: ks.DecorateENV([]v12.EnvVar{
							{
								Name:  "KC_HOSTNAME",
								Value: ks.HostName,
							},
							{
								Name:  "KC_HTTPS_PORT",
								Value: strconv.Itoa(HttpsPort),
							},
							{
								Name:  "KC_HTTP_MANAGEMENT_PORT",
								Value: strconv.Itoa(ManagementPort),
							},
							{
								Name:  "KC_HEALTH_ENABLED",
								Value: strconv.FormatBool(true),
							},
							{
								Name:  "KC_CACHE",
								Value: "ispn",
							},
							{
								Name:  "KC_CACHE_STACK",
								Value: "kubernetes",
							},
							getENV("KC_BOOTSTRAP_ADMIN_USERNAME", ks.Keycloak.Spec.Admin.Username),
							getENV("KC_BOOTSTRAP_ADMIN_PASSWORD", ks.Keycloak.Spec.Admin.Password),
							{
								Name:  "KC_TRUSTSTORE_PATHS",
								Value: "conf/truststores,/var/run/secrets/kubernetes.io/serviceaccount/ca.crt,/var/run/secrets/kubernetes.io/serviceaccount/service-ca.crt",
							},
							{
								Name:  "KC_TRACING_SERVICE_NAME",
								Value: ks.Keycloak.Name,
							},
							{
								Name:  "KC_TRACING_RESOURCE_ATTRIBUTES",
								Value: fmt.Sprintf("k8s.namespace.name=%s", ks.Keycloak.Namespace),
							},
							{
								Name:  "KC_METRICS_ENABLED",
								Value: strconv.FormatBool(true),
							},
							{
								Name:  "KC_HTTPS_CERTIFICATE_FILE",
								Value: "/mnt/certificates/tls.crt",
							},
							{
								Name:  "KC_HTTPS_CERTIFICATE_KEY_FILE",
								Value: "/mnt/certificates/tls.key",
							},
						}),
						Resources: ks.decorateSizing(),
						LivenessProbe: &v12.Probe{
							ProbeHandler: v12.ProbeHandler{
								HTTPGet: &v12.HTTPGetAction{
									Path: "/health/live",
									Port: intstr.IntOrString{
										IntVal: ManagementPort,
									},
									Scheme: v12.URISchemeHTTPS,
								},
							},
							PeriodSeconds:    10,
							FailureThreshold: 3,
						},
						ReadinessProbe: &v12.Probe{
							ProbeHandler: v12.ProbeHandler{
								HTTPGet: &v12.HTTPGetAction{
									Path: "/health/ready",
									Port: intstr.IntOrString{
										IntVal: ManagementPort,
									},
									Scheme: v12.URISchemeHTTPS,
								},
							},
							PeriodSeconds:    10,
							FailureThreshold: 3,
						},
						StartupProbe: &v12.Probe{
							ProbeHandler: v12.ProbeHandler{
								HTTPGet: &v12.HTTPGetAction{
									Path: "/health/started",
									Port: intstr.IntOrString{
										IntVal: ManagementPort,
									},
									Scheme: v12.URISchemeHTTPS,
								},
							},
							PeriodSeconds:    1,
							FailureThreshold: 600,
						},
						VolumeMounts: ks.DecorateVolumeMounts(
							[]v12.VolumeMount{
								{
									Name:      "keycloak-tls-certificates",
									MountPath: "/mnt/certificates",
								},
								{
									Name:      "providers",
									MountPath: realm.ProvidersPATH,
								},
								{
									Name:      constants.TrustedCaVolume,
									MountPath: constants.TrustedCaVolumeMountPath,
									ReadOnly:  true,
								},
							}),
					},
				},
				Volumes: ks.DecorateVolume(
					[]v12.Volume{
						{
							Name: "keycloak-tls-certificates",
							VolumeSource: v12.VolumeSource{
								Secret: &v12.SecretVolumeSource{
									SecretName:  GetTLSSecretName(ks.Keycloak),
									DefaultMode: &[]int32{420}[0],
									Optional:    &[]bool{false}[0],
								},
							},
						},
						{
							Name: "providers",
							VolumeSource: v12.VolumeSource{
								EmptyDir: &v12.EmptyDirVolumeSource{},
							},
						},
					}),
			},
		},
	}

	err := controllerutil.SetControllerReference(ks.Keycloak, ks.Resource, ks.Scheme)
	if err != nil {
		return err
	}

	return nil
}

func (ks *RHBKStatefulSet) CreateOrUpdate(ctx context.Context, c client.Client) error {
	ks.Resource = &v1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:      GetStatefulSetName(ks.Keycloak),
			Namespace: ks.Keycloak.Namespace,
		},
	}
	_, err := controllerutil.CreateOrUpdate(ctx, c, ks.Resource, ks.Build)

	return err
}
