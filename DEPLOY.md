#### Run the e2e suite
A release needs a green e2e run on OpenShift, recorded in `docs/e2e-runs.md`.
CI blocks a new version in `catalog/channels.yaml` without it. See [docs/e2e.md](docs/e2e.md).

#### Update release version in Makefile
``VERSION ?= {{VERSION}}`` for example 0.0.5

#### Build & push operator image
``make manifests build docker-build docker-push``

### Build & push Bundle image
``make bundle bundle-build bundle-push``

### Release through the catalog
1. Set the new version in `catalog/channels.yaml`. It must be the next version
   after the latest git tag. Extend `skipRange` up to the new version, so that
   every released version can upgrade:
    ```
    entries:
      - name: rhbk-operator.v0.0.24
        skipRange: ">=0.0.1 <0.0.24"
    ```
2. Run `make catalog-validate`. It fails when a released version has no upgrade
   path, or when the push workflow would not publish the version. CI runs it on
   each pull request.
3. Merge the change. The push workflow pushes the operator and bundle images,
   renders `catalog/release/index.yaml`, and validates it with `opm validate`.
   Then it pushes the catalog image and creates the tag.

#### More information
https://docs.openshift.com/container-platform/4.17/operators/admin/olm-managing-custom-catalogs.html
