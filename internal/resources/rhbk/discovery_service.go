package rhbk

import (
	"context"

	"github.com/stakater/rhbk-operator/internal/resources"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

type RHBKDiscoveryService struct {
	Keycloak *v1alpha1.Keycloak
	Scheme   *runtime.Scheme
	Resource *v1.Service
}

const DiscoveryPort = 7800

// FailureDetectionPort is where JGroups FD_SOCK2 listens: the "kubernetes"
// cache stack sets it to the transport port plus 50000.
const FailureDetectionPort = DiscoveryPort + 50000

func GetDiscoverySvcName(cr *v1alpha1.Keycloak) string {
	return cr.Name + "-discovery"
}

func (s *RHBKDiscoveryService) Build() error {
	defaultLabels := map[string]string{}
	resources.DecorateDefaultLabels(defaultLabels)

	s.Resource.Labels = defaultLabels
	s.Resource.Spec = v1.ServiceSpec{
		ClusterIP:                "None",
		PublishNotReadyAddresses: true,
		Ports: []v1.ServicePort{
			{
				Name:     "tcp",
				Protocol: v1.ProtocolTCP,
				Port:     DiscoveryPort,
				TargetPort: intstr.IntOrString{
					IntVal: DiscoveryPort,
				},
			},
		},
		Selector: map[string]string{
			"app": "rhbk",
		},
	}

	err := controllerutil.SetControllerReference(s.Keycloak, s.Resource, s.Scheme)
	if err != nil {
		return err
	}

	return nil
}

func (s *RHBKDiscoveryService) CreateOrUpdate(ctx context.Context, c client.Client) error {
	s.Resource = &v1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      GetDiscoverySvcName(s.Keycloak),
			Namespace: s.Keycloak.Namespace,
		},
	}
	_, err := controllerutil.CreateOrUpdate(ctx, c, s.Resource, s.Build)
	return err
}
