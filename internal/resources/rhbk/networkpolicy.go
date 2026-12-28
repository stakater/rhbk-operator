package rhbk

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	"github.com/stakater/rhbk-operator/internal/resources"
)

// Standard OpenShift namespace policy-group labels.
const (
	routerNamespaceLabel        = "policy-group.network.openshift.io/ingress"
	hostNetworkNamespaceLabel   = "policy-group.network.openshift.io/host-network"
	monitoringNamespaceLabel    = "network.openshift.io/policy-group"
	monitoringNamespaceLabelVal = "monitoring"
)

// RHBKNetworkPolicy isolates an instance's pods (SEC.4 / issue #7):
// JGroups only from the instance's own namespace peers, HTTPS only from the
// router, management only from monitoring. Egress is deliberately untouched
// (database, provider downloads, IdP federation, DNS).
type RHBKNetworkPolicy struct {
	Keycloak *v1alpha1.Keycloak
	Scheme   *runtime.Scheme
	Resource *networkingv1.NetworkPolicy
}

func GetNetworkPolicyName(cr *v1alpha1.Keycloak) string {
	return cr.Name + "-rhbk"
}

func (np *RHBKNetworkPolicy) Build() error {
	defaultLabels := map[string]string{}
	resources.DecorateDefaultLabels(defaultLabels)

	tcp := corev1.ProtocolTCP
	ports := func(numbers ...int32) []networkingv1.NetworkPolicyPort {
		var list []networkingv1.NetworkPolicyPort
		for _, p := range numbers {
			list = append(list, networkingv1.NetworkPolicyPort{
				Protocol: &tcp,
				Port:     &intstr.IntOrString{IntVal: p},
			})
		}
		return list
	}

	np.Resource.Labels = defaultLabels
	np.Resource.Spec = networkingv1.NetworkPolicySpec{
		PodSelector: metav1.LabelSelector{
			MatchLabels: defaultLabels,
		},
		PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		Ingress: []networkingv1.NetworkPolicyIngressRule{
			{
				// JGroups/Infinispan: same-namespace RHBK pods only.
				Ports: ports(DiscoveryPort, FailureDetectionPort),
				From: []networkingv1.NetworkPolicyPeer{
					{
						PodSelector: &metav1.LabelSelector{
							MatchLabels: defaultLabels,
						},
					},
				},
			},
			{
				// HTTPS: only via the OpenShift router. With the HostNetwork
				// strategy (the on-premise default) the router's traffic comes
				// from a node, which only the host-network label matches.
				Ports: ports(HttpsPort),
				From: []networkingv1.NetworkPolicyPeer{
					{
						NamespaceSelector: &metav1.LabelSelector{
							MatchLabels: map[string]string{routerNamespaceLabel: ""},
						},
					},
					{
						NamespaceSelector: &metav1.LabelSelector{
							MatchLabels: map[string]string{hostNetworkNamespaceLabel: ""},
						},
					},
				},
			},
			{
				// Management (health/metrics): only from monitoring.
				// Kubelet probes are admitted by OVN-K regardless.
				Ports: ports(ManagementPort),
				From: []networkingv1.NetworkPolicyPeer{
					{
						NamespaceSelector: &metav1.LabelSelector{
							MatchLabels: map[string]string{monitoringNamespaceLabel: monitoringNamespaceLabelVal},
						},
					},
				},
			},
		},
	}

	return controllerutil.SetControllerReference(np.Keycloak, np.Resource, np.Scheme)
}

func (np *RHBKNetworkPolicy) CreateOrUpdate(ctx context.Context, c client.Client) error {
	np.Resource = &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      GetNetworkPolicyName(np.Keycloak),
			Namespace: np.Keycloak.Namespace,
		},
	}
	_, err := controllerutil.CreateOrUpdate(ctx, c, np.Resource, np.Build)

	return err
}
