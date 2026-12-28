package utils

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/onsi/ginkgo/v2"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
)

// Settings of the suite; docs/e2e.md describes them.
const (
	operatorImageEnv  = "E2E_OPERATOR_IMG"
	exposeRegistryEnv = "E2E_EXPOSE_REGISTRY"
	allowExistingEnv  = "E2E_ALLOW_EXISTING"
)

const registryConfig = "configs.imageregistry.operator.openshift.io/cluster"

type E2ETestEnv struct {
	K8sClient     client.Client
	DynamicClient *dynamic.DynamicClient
	Environment   *envtest.Environment
	Scheme        *runtime.Scheme

	restConfig        *rest.Config
	operatorNamespace string
	dockerUSer        string
	imageStream       string
	imageName         string
	imageTag          string

	// registryPatched is true while the cluster has our defaultRoute patch.
	registryPatched bool
}

func NewE2ETestEnv(operatorName string) *E2ETestEnv {
	env := &E2ETestEnv{
		Scheme:            scheme.Scheme,
		operatorNamespace: fmt.Sprintf("%s-operator-system", operatorName),
		imageStream:       "e2e",
		dockerUSer:        "e2e-docker",
		imageName:         operatorName,
		imageTag:          "e2e",
	}

	return env
}

func (env *E2ETestEnv) Setup() (err error) {
	// TestMain does not call Teardown after a failed Setup.
	defer func() {
		if err != nil {
			err = errors.Join(err, env.restoreRegistry())
		}
	}()

	env.Environment = &envtest.Environment{
		// Set to true to use an existing cluster
		UseExistingCluster: &[]bool{true}[0],
	}

	env.restConfig, err = env.Environment.Start()
	if err != nil || env.restConfig == nil {
		return fmt.Errorf("failed to setup rest-config: %w", err)
	}

	err = v1alpha1.AddToScheme(env.Scheme)
	if err != nil {
		return fmt.Errorf("failed to setup scheme: %s", err.Error())
	}

	// Create a client for the test
	env.K8sClient, err = client.New(env.restConfig, client.Options{Scheme: env.Scheme})
	if err != nil || env.K8sClient == nil {
		return fmt.Errorf("failed to setup K8sClient: %s", err.Error())
	}

	// Create a dynamic client for the test
	env.DynamicClient = dynamic.NewForConfigOrDie(env.restConfig)
	if err != nil || env.DynamicClient == nil {
		return fmt.Errorf("failed to setup Dynamic client: %s", err.Error())
	}

	if err = refuseExistingInstances(); err != nil {
		return err
	}

	// Create namespace for the operator
	ginkgo.GinkgoWriter.Println("creating operator namespace")
	_, err = Run("sh", "-c", fmt.Sprintf(
		"oc new-project %s || oc project %s",
		env.operatorNamespace,
		env.operatorNamespace,
	))
	if err != nil {
		return fmt.Errorf("failed to create operator namespace: %s", err.Error())
	}

	image := os.Getenv(operatorImageEnv)
	if image == "" {
		image, err = env.buildAndPushImage()
		if err != nil {
			return err
		}
	}

	ginkgo.GinkgoWriter.Println("installing CRDs")
	_, err = Run("make", "install")
	if err != nil {
		return fmt.Errorf("failed to install operator CRDs: %s", err.Error())
	}

	ginkgo.GinkgoWriter.Println("deploying the operator")
	_, err = Run("make", "deploy", fmt.Sprintf("IMG=%s", image))
	if err != nil {
		return fmt.Errorf("failed to deploy operator: %s", err.Error())
	}

	return env.waitForController()
}

func optedIn(name string) bool {
	return os.Getenv(name) == "true"
}

// refuseExistingInstances stops the suite before it changes a cluster that
// has Keycloak instances: the operator under test would reconcile them too.
func refuseExistingInstances() error {
	if optedIn(allowExistingEnv) {
		return nil
	}

	crd, err := Run("oc", "get", "crd", "keycloaks.sso.stakater.com", "--ignore-not-found", "-o", "name")
	if err != nil {
		return fmt.Errorf("failed to look for the Keycloak CRD: %w", err)
	}
	if crd == "" {
		return nil
	}

	instances, err := Run("oc", "get", "keycloaks.sso.stakater.com", "-A",
		"-o", "jsonpath={range .items[*]}{.metadata.namespace}/{.metadata.name} {end}")
	if err != nil {
		return fmt.Errorf("failed to list Keycloak instances: %w", err)
	}
	if instances != "" {
		return fmt.Errorf("the cluster has Keycloak instances that the operator under test would take over: %s; "+
			"use another cluster, or set %s=true if they are leftovers of this suite", instances, allowExistingEnv)
	}

	return nil
}

// buildAndPushImage builds the operator, pushes it to the in-cluster registry
// and returns the reference that pods can pull.
func (env *E2ETestEnv) buildAndPushImage() (string, error) {
	// Create user for pushing images
	ginkgo.GinkgoWriter.Println("creating docker user")
	_, err := Run("sh", "-c", fmt.Sprintf(
		"oc create serviceaccount %s || echo 'Service account already exists'",
		env.dockerUSer,
	))
	if err != nil {
		return "", fmt.Errorf("failed to create docker user: %s", err.Error())
	}

	ginkgo.GinkgoWriter.Println("grant docker user permissions")
	_, err = Run("oc", "policy", "add-role-to-user", "system:image-builder", "-z", env.dockerUSer)
	if err != nil {
		return "", fmt.Errorf("failed to grant docker user permissions: %s", err.Error())
	}

	ginkgo.GinkgoWriter.Println("creating image-stream")
	_, err = Run("sh", "-c", fmt.Sprintf("oc create is %s || echo 'Image-stream already exists'", env.imageStream))
	if err != nil {
		return "", fmt.Errorf("failed to create image-stream: %s", err.Error())
	}

	route, err := env.registryRoute()
	if err != nil {
		return "", err
	}

	ginkgo.GinkgoWriter.Println("create sa token")
	output, err := Run("oc", "create", "token", env.dockerUSer, "-n", env.operatorNamespace)
	if err != nil {
		return "", fmt.Errorf("failed to create sa token: %s", err.Error())
	}
	err = SetShellENV("SA_TOKEN", output)
	if err != nil {
		return "", fmt.Errorf("failed to set sa token ENV: %s", err.Error())
	}

	ginkgo.GinkgoWriter.Println("login to image-stream")
	_, err = RunShell("docker", "login", "-u", env.dockerUSer, "-p $SA_TOKEN", route)
	if err != nil {
		return "", err
	}

	var e2eTestimage = fmt.Sprintf("%s/%s/%s:%s", route, env.operatorNamespace, env.imageName, env.imageTag)
	ginkgo.GinkgoWriter.Println("building the manager(Operator) image")
	_, err = Run("make", "docker-build", fmt.Sprintf("IMG=%s", e2eTestimage))
	if err != nil {
		return "", fmt.Errorf("failed to build operator image: %s", err.Error())
	}

	ginkgo.GinkgoWriter.Println("push the manager(Operator) image to image-stream")
	_, err = RunShell("docker", "push", e2eTestimage)
	if err != nil {
		return "", fmt.Errorf("failed to push operator image: %s", err.Error())
	}

	ginkgo.GinkgoWriter.Println("get the image url for direct referencing")
	output, err = RunShell(
		"oc", "get", "istag",
		fmt.Sprintf("%s:%s", env.imageName, env.imageTag),
		"-o", "jsonpath='{.image.dockerImageReference}'",
	)
	if err != nil {
		return "", fmt.Errorf("failed to fetch pushed image url: %s", err.Error())
	}

	return output, nil
}

// registryRoute returns the host of the image registry's default route. The
// route is a cluster-wide setting, so the suite only turns it on when asked
// to, and restoreRegistry turns it off again.
func (env *E2ETestEnv) registryRoute() (string, error) {
	exposed, err := Run("oc", "get", registryConfig, "-o", "jsonpath={.spec.defaultRoute}")
	if err != nil {
		return "", fmt.Errorf("failed to read the image registry config: %w", err)
	}

	if exposed != "true" {
		if !optedIn(exposeRegistryEnv) {
			return "", fmt.Errorf("the image registry has no default route: set %s to an image the cluster can pull, "+
				"or set %s=true to expose the registry during the run", operatorImageEnv, exposeRegistryEnv)
		}

		ginkgo.GinkgoWriter.Println("exposing the image registry for this run")
		// Set first: a patch that reports an error can still have landed.
		env.registryPatched = true
		if err = patchDefaultRoute(true); err != nil {
			return "", err
		}
	}

	var host string
	var lastErr error
	err = wait.PollUntilContextTimeout(context.Background(), time.Second, time.Minute, true,
		func(context.Context) (bool, error) {
			host, lastErr = Run("oc", "get", "route", "default-route",
				"-n", "openshift-image-registry", "--template={{ .spec.host }}")
			return lastErr == nil && host != "", nil
		})
	if err != nil {
		return "", fmt.Errorf("failed to fetch the image registry route: %w", errors.Join(err, lastErr))
	}

	return host, nil
}

func (env *E2ETestEnv) restoreRegistry() error {
	if !env.registryPatched {
		return nil
	}

	if err := patchDefaultRoute(false); err != nil {
		return err
	}
	env.registryPatched = false

	return nil
}

func patchDefaultRoute(exposed bool) error {
	_, err := Run("oc", "patch", registryConfig, "--type=merge",
		"-p", fmt.Sprintf(`{"spec":{"defaultRoute":%t}}`, exposed))
	if err != nil {
		return fmt.Errorf("failed to set defaultRoute=%t on the image registry: %w", exposed, err)
	}

	return nil
}

func (env *E2ETestEnv) waitForController() error {
	ginkgo.GinkgoWriter.Println("waiting for the controller-manager rollout")
	_, err := Run("oc", "rollout", "status", "deployment/rhbk-operator-controller-manager",
		"-n", env.operatorNamespace, "--timeout=3m")
	if err != nil {
		return fmt.Errorf("the operator did not start: %w", err)
	}

	return nil
}

func (env *E2ETestEnv) Teardown() error {
	ginkgo.GinkgoWriter.Println("deleting operator namespace")
	_, err := Run("oc", "delete", "project", env.operatorNamespace)

	return errors.Join(err, env.restoreRegistry(), env.Environment.Stop())
}

var TestEnvironment *E2ETestEnv
