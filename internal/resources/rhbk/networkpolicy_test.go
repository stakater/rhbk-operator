package rhbk

import (
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestNetworkPolicyBuild(t *testing.T) {
	cr := baseKeycloak(nil)
	np := &RHBKNetworkPolicy{
		Keycloak: cr,
		Scheme:   testScheme(t),
		Resource: &networkingv1.NetworkPolicy{
			ObjectMeta: metav1.ObjectMeta{
				Name:      GetNetworkPolicyName(cr),
				Namespace: cr.Namespace,
			},
		},
	}
	if err := np.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	spec := np.Resource.Spec

	if got := spec.PodSelector.MatchLabels["app"]; got != "rhbk" {
		t.Errorf("podSelector must target the RHBK pods, got %v", spec.PodSelector.MatchLabels)
	}
	if len(spec.PolicyTypes) != 1 || spec.PolicyTypes[0] != networkingv1.PolicyTypeIngress {
		t.Errorf("policyTypes must be [Ingress] (egress untouched), got %v", spec.PolicyTypes)
	}
	if len(spec.Ingress) != 3 {
		t.Fatalf("expected 3 ingress rules (jgroups, https, management), got %d", len(spec.Ingress))
	}

	namespace := func(label, value string) networkingv1.NetworkPolicyPeer {
		return networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{label: value},
		}}
	}
	want := []struct {
		ports []int
		from  []networkingv1.NetworkPolicyPeer
	}{
		// No namespace selector: other namespaces must not reach the cache.
		{[]int{7800, 57800}, []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{"app": "rhbk"},
		}}}},
		{[]int{8443}, []networkingv1.NetworkPolicyPeer{
			namespace("policy-group.network.openshift.io/ingress", ""),
			namespace("policy-group.network.openshift.io/host-network", ""),
		}},
		{[]int{9000}, []networkingv1.NetworkPolicyPeer{
			namespace("network.openshift.io/policy-group", "monitoring"),
		}},
	}

	for i, w := range want {
		r := spec.Ingress[i]
		var ports []int
		for _, p := range r.Ports {
			if p.Protocol == nil || *p.Protocol != corev1.ProtocolTCP {
				t.Errorf("rule %d: expected TCP, got %v", i, p.Protocol)
			}
			ports = append(ports, p.Port.IntValue())
		}
		if !reflect.DeepEqual(ports, w.ports) {
			t.Errorf("rule %d: ports = %v, want %v", i, ports, w.ports)
		}
		if !reflect.DeepEqual(r.From, w.from) {
			t.Errorf("rule %d: from = %+v, want %+v", i, r.From, w.from)
		}
	}

	if len(np.Resource.OwnerReferences) != 1 || np.Resource.OwnerReferences[0].Name != cr.Name {
		t.Errorf("policy must be owned by the Keycloak CR, got %+v", np.Resource.OwnerReferences)
	}
}
