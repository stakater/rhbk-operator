# ADR 0002 — e2e runs on OpenShift before a release, with recorded evidence

Date: 2026-12-28 · Status: **Proposed** · Story: DX.3 (issues #21, #29)

## Context

The e2e suite is the only check of the real behavior: Routes, service-CA TLS,
and a realm import into a running Keycloak. Nothing runs it, so a release
ships on envtest and a container build.

The suite needs OpenShift. The shared CI has an e2e job (label
`e2e/on-build`), but that job has no OpenShift cluster, so it cannot run this
suite.

A release is a merge that adds a version to `catalog/channels.yaml`. The push
workflow then publishes the images and creates the tag.

## Decision

1. A person runs `make test-e2e` on an OpenShift cluster before each release.
   A single-node cluster is sufficient.
2. The person records the run as a row in `docs/e2e-runs.md`.
3. `hack/check-release-gate.sh` enforces the record. A new version in
   `catalog/channels.yaml` needs a row with the result `pass`. The code must
   not have changed since the tested commit. The pull request workflow and the
   push workflow run the check, and the push workflow publishes nothing when
   it fails.

## Rejected alternatives

- **kind with fake Route and service-CA support.** It tests the fakes, not the
  OpenShift behavior that this operator exists for.
- **A nightly run on a shared cluster.** It needs cluster credentials in
  GitHub and an owner for the cluster. It can come later, and it can write the
  same record.
- **A checklist in DEPLOY.md without a check.** Nothing stops a release that
  skips it. That is the situation today.

## Consequences

- A release needs a cluster and about an hour of run time.
- A code change after the run, including a dependency update, needs a new run.
- The gate trusts the record. A reviewer must check the evidence link.
