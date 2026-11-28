package rhbk

import (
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

	type rule struct {
		port int32
		// exactly one of:
		fromPodApp       string // same-namespace pod selector
		fromNamespaceKey string // namespace selector label key
		fromNamespaceVal string
	}
	want := []rule{
		{port: DiscoveryPort, fromPodApp: "rhbk"},
		{port: HttpsPort, fromNamespaceKey: "policy-group.network.openshift.io/ingress", fromNamespaceVal: ""},
		{port: ManagementPort, fromNamespaceKey: "network.openshift.io/policy-group", fromNamespaceVal: "monitoring"},
	}

	for i, w := range want {
		r := spec.Ingress[i]
		if len(r.Ports) != 1 || r.Ports[0].Port == nil || r.Ports[0].Port.IntValue() != int(w.port) {
			t.Errorf("rule %d: expected port %d, got %+v", i, w.port, r.Ports)
		}
		if r.Ports[0].Protocol == nil || *r.Ports[0].Protocol != corev1.ProtocolTCP {
			t.Errorf("rule %d: expected TCP", i)
		}
		if len(r.From) != 1 {
			t.Fatalf("rule %d: expected exactly 1 peer, got %d", i, len(r.From))
		}
		peer := r.From[0]
		if w.fromPodApp != "" {
			if peer.PodSelector == nil || peer.PodSelector.MatchLabels["app"] != w.fromPodApp {
				t.Errorf("rule %d: expected same-namespace pod peer app=%s, got %+v", i, w.fromPodApp, peer)
			}
			if peer.NamespaceSelector != nil {
				t.Errorf("rule %d: jgroups peer must NOT select other namespaces (tenant isolation)", i)
			}
		} else {
			if peer.NamespaceSelector == nil {
				t.Fatalf("rule %d: expected namespace peer, got %+v", i, peer)
			}
			if got, ok := peer.NamespaceSelector.MatchLabels[w.fromNamespaceKey]; !ok || got != w.fromNamespaceVal {
				t.Errorf("rule %d: expected namespace label %s=%q, got %v",
					i, w.fromNamespaceKey, w.fromNamespaceVal, peer.NamespaceSelector.MatchLabels)
			}
		}
	}

	if len(np.Resource.OwnerReferences) != 1 || np.Resource.OwnerReferences[0].Name != cr.Name {
		t.Errorf("policy must be owned by the Keycloak CR, got %+v", np.Resource.OwnerReferences)
	}
}
