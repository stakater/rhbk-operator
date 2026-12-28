# DX.3 — e2e harness that anyone can run, and a release gate

Story: `docs/roadmap.md` DX.3. Driver: issues #21 and #29.

## Why (one paragraph)

The e2e suite exists, but nothing runs it and no page tells how. It leaves a
cluster-wide registry change behind. It also hides a failed operator rollout:
`Setup` drops the result of `verifyControllerUp`, so the failure shows later as
a timeout in a test. `make test-e2e` uses the 10-minute limit of `go test`,
but one instance alone may take 10 minutes to start.

## Governing constraints

- ADR 0002 (this change): where the suite runs, and the release record.
- Invariant 2 (tenant isolation): the operator is cluster-scoped, so a test
  operator on a shared cluster reconciles the instances of real teams.
- Invariant 4 (honest status): a failed setup must report the failure.

## Design

- `test/utils/env.go`: `Setup` returns the rollout error. `E2E_OPERATOR_IMG`
  skips the image build. The registry patch needs `E2E_EXPOSE_REGISTRY=true`
  and is undone in `Teardown` and after a failed `Setup`. `Setup` refuses a
  cluster that has Keycloak instances.
- `Makefile`: `test-e2e` gets a time limit and never uses a cached result.
  `release-gate` is new.
- `hack/check-release-gate.sh`: the gate of ADR 0002. The pull request and push
  workflows call it.
- `docs/e2e.md`, `docs/e2e-runs.md`, `DEPLOY.md`.

No change to the operator, the CRDs or the RBAC.

## Tests (red first)

- `test/utils/env_test.go`, with a fake `oc`: a failed rollout is an error; the
  registry is patched only after opt-in and is restored; a cluster with
  instances is refused.
- `hack/release_gate_test.go`, in a temporary git repository: no new version,
  no row, failed row, other version, unknown commit, changed code, green run.

## Out of scope

- A scheduled run in CI (ADR 0002).
- Upgrade and isolation tests (#23, #24) and the OLM upgrade test (#28).

## Done means

`make test` and `make lint` green, no diff from `make manifests generate`, and
one full run on OpenShift recorded in `docs/e2e-runs.md`.
