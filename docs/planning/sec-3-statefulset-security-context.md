# SEC.3 — restricted securityContext on RHBK pods

Story: `docs/roadmap.md` SEC.3 (👍 Approved 2026-11-28). Driver: issue #6
(StatefulSet sets no securityContext at pod or container level).

## Why (one paragraph)

The generated StatefulSet declares no `securityContext` anywhere: no
`runAsNonRoot`, no seccomp profile, no capability drop, no
`allowPrivilegeEscalation: false`. Today OpenShift's restricted SCC injects
sane defaults, but the posture is implicit: the pods fail `restricted-v2`/Pod
Security Admission review, behave differently on clusters with looser SCC
policy, and the workload cannot state its own security contract. The realm
import Job deep-copies the StatefulSet pod template
(`internal/resources/realm/realm_import_job.go`), so the gap is cloned into
every import job too.

## Governing constraints

- CLAUDE.md invariant 3 (idempotent builders) — the contexts are set inside
  `Build()`, which runs under `CreateOrUpdate`; same input, same output.
- CLAUDE.md "OpenShift awareness is explicit, in the builders" — we must NOT
  set `runAsUser`/`fsGroup`: OpenShift assigns UIDs from the namespace range
  and a hardcoded UID would violate the restricted SCC, not satisfy it.
- Invariant 5 (no silent scope-widening) — `readOnlyRootFilesystem` is out of
  scope (below), stated honestly rather than half-done.

## Design

- New `internal/resources/securitycontext.go` (package `resources`, already
  imported by the rhbk builder; realm can import it without a cycle):
  - `RestrictedPodSecurityContext() *corev1.PodSecurityContext` —
    `runAsNonRoot: true`, `seccompProfile: {type: RuntimeDefault}`.
  - `RestrictedContainerSecurityContext() *corev1.SecurityContext` —
    `allowPrivilegeEscalation: false`, `capabilities: {drop: [ALL]}`,
    `runAsNonRoot: true`, `seccompProfile: {type: RuntimeDefault}`.
- `internal/resources/rhbk/statefulset.go` `Build()`: set the pod context on
  `Template.Spec.SecurityContext` and the container context on the RHBK
  container.
- `internal/resources/realm/providers_import_init_container.go`
  `GetInitContainer()`: set the container context on the `fetch` container.
- Realm import Job needs no change: it deep-copies the hardened template —
  pinned by a regression test, not assumed.
- NOT changing: CRD types, RBAC, probes, images, volumes.

## Tests (red first)

- `internal/resources/rhbk/statefulset_test.go` (new): table-driven unit test
  over `Build()` asserting pod-level context (runAsNonRoot, seccomp
  RuntimeDefault, no runAsUser) and container-level context on the RHBK
  container; with providers set, the init container too.
- `internal/resources/realm/realm_import_job_test.go` (new): `Build()` on a
  hardened template → job pod template keeps pod + container contexts.
- Existing envtest Its stay green (they assert no securityContext today).

## Out of scope

- `readOnlyRootFilesystem`: Keycloak writes under `/opt/keycloak` at
  `kc.sh build`/start (quarkus cache, tmp); enabling it needs extra emptyDir
  mounts and a live-cluster verification. Accepted limitation for this story;
  revisit when #21 gives us a real e2e lane.
- e2e proof on OpenShift restricted-v2 (story Done line mentions it): no
  cluster in this environment — explicitly deferred to the #21/#23 e2e work,
  stated in the PR.
- NetworkPolicies (#7, SEC.4), image digest pinning (#9, SEC.6).

## Done means

Unit tests red before, green after; `make test` + `make lint` green;
manifests/deepcopy no-diff (no CRD change); roadmap SEC.3 ✅ with this plan
linked; closes #6 (e2e-on-OpenShift caveat recorded there).
