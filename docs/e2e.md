# Run the e2e suite

The suite in `test/e2e/` builds the operator, deploys it to an OpenShift
cluster, and tests it against a running Keycloak.

## Prerequisites

- An OpenShift cluster without Keycloak instances of this operator. The
  operator under test would reconcile them too, so the suite stops when it
  finds one.
- `oc` with a cluster-admin login. The suite uses the current context.
- Pull access to `registry.redhat.io` from the cluster (the global pull
  secret).
- `kubectl`, `make` and Go.
- `docker`, unless you set `E2E_OPERATOR_IMG`.

## Run it

Use an image that the cluster can pull, for example the image that CI builds
for a pull request:

```sh
export E2E_OPERATOR_IMG=ghcr.io/stakater/rhbk-operator:<tag>
make test-e2e
```

Without `E2E_OPERATOR_IMG`, the suite builds the image and pushes it to the
registry of the cluster. That registry needs its default route:

```sh
E2E_EXPOSE_REGISTRY=true make test-e2e
```

| Variable | Default | Effect |
|---|---|---|
| `E2E_OPERATOR_IMG` | empty | Deploys this image. The suite does not build an image or use the cluster registry. |
| `E2E_EXPOSE_REGISTRY` | `false` | Lets the suite set `defaultRoute: true` on the cluster image registry. The suite sets it back to `false` at the end. |
| `E2E_ALLOW_EXISTING` | `false` | Runs although the cluster has Keycloak instances. Use it only for leftovers of an aborted run. |
| `E2E_RHBK_VERSION` | `26.0-6` | The RHBK version that the upgrade test starts from. |
| `E2E_RHBK_UPGRADE_VERSION` | `26.2-21` | The RHBK version that the upgrade test goes to. |
| `E2E_TIMEOUT` | `90m` | The time limit for the full suite. |

## What the suite changes

- It creates the project `rhbk-operator-system` and the projects of the tests,
  and deletes them at the end.
- It installs the CRDs and the cluster roles of the operator. They stay on the
  cluster. `make undeploy` removes them, and it also deletes every Keycloak
  instance on the cluster.
- `make deploy` writes the image into `config/manager/kustomization.yaml`. Do
  not commit that change.
- If you stop the suite with a signal, the cleanup can be incomplete. Check the
  registry setting:
  `oc get configs.imageregistry.operator.openshift.io/cluster -o jsonpath='{.spec.defaultRoute}'`.

## Before a release

1. Run the suite on the commit of `main` that you want to release.
2. Add a row to [e2e-runs.md](e2e-runs.md) in the pull request that adds the
   version to `catalog/channels.yaml`.
3. Run `make release-gate`. CI runs the same check.
