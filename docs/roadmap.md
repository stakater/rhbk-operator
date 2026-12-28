# rhbk-operator — Delivery Roadmap

The delivery view: epics → user stories, where every story delivers tangible,
demo-able output. The method behind this file — the loop, the lifecycle gate,
the planning-doc contract — is codified in [method.md](method.md).

## How we work

- **Story format:** *As a `<role>`, I want `<capability>`, so that `<value>`* —
  with a **Done:** acceptance line. Stories are coded (`SEC.1`, `TEN.1`, …).
- **Story lifecycle:** **📝 Draft** (written, not agreed — may be re-scoped or
  killed) → **👍 Approved** (greenlit) → **🔨 In progress** → **✅ Done** (Done
  line met, `make test` + `make lint` green, planning doc linked). Nothing moves
  from Draft to In-progress without explicit approval.
- **One story at a time**, end-to-end, then demoed — no big horizontal layers.
- Security findings live as labeled GitHub issues; a story references the
  issue(s) it closes.

## Vision (one paragraph)

Give every team their **own RHBK instance** — own namespace, own realms, own
`spec.version`, own upgrade schedule — managed by one cluster-scoped operator,
with isolation strong enough that no team can touch another team's instance.
The operator automates the OpenShift toil (TLS, Routes, monitoring, realm
import, providers, sizing) that makes self-service Keycloak otherwise
impractical. Upgrade independence without isolation is a liability; the SEC
epic is what makes the TEN epic safe to offer.

## Epic TEN — per-team instances

| Story | Status |
|---|---|
| **TEN.1** — As a platform engineer, I want each team to run its own `Keycloak` CR in its own namespace with an independently chosen `spec.version`, so that teams upgrade on their own schedule without coordinating. **Done:** tenancy model documented (namespace-per-team, DB-per-instance, resource expectations); two instances on different versions upgrade independently in e2e; cross-tenant isolation stories (SEC.1) referenced as prerequisites. [Plan](planning/ten-1-tenancy-model.md) · closes #14; [e2e plan](planning/ten-1-upgrade-isolation-e2e.md), live run pending #23/#24 | 🔨 In progress |

## Epic SEC — security hardening

| Story | Status |
|---|---|
| **SEC.1** — As a team admin, I want `KeycloakImport` to be unable to target a `Keycloak` instance in another namespace (or only via explicit opt-in on the target CR), so that no other team can create or overwrite realms in my instance. **Done:** cross-namespace import is rejected (or gated by target-side allowlist); envtest proves the denial; existing same-namespace flow untouched. [Plan](planning/sec-1-import-authorization.md) · closes #4 | ✅ Done |
| **SEC.2** — As a platform engineer, I want provider JARs verified against a required checksum before they reach the Keycloak classpath, so that a compromised download URL cannot inject code into our IdP. **Done:** `spec.providers[].sha256` required; init container verifies and fails closed; test covers mismatch. [Plan](planning/sec-2-provider-sha256.md) · closes #5 | ✅ Done |
| **SEC.3** — As a platform engineer, I want the RHBK StatefulSet to set an explicit restricted securityContext, so that pods pass `restricted-v2`/PSA without relying on SCC defaults. **Done:** runAsNonRoot, seccompProfile, drop ALL capabilities, no privilege escalation set on pod + containers; e2e green on OpenShift. [Plan](planning/sec-3-statefulset-security-context.md) · closes #6 | ✅ Done |
| **SEC.4** — As a team admin, I want the operator to create NetworkPolicies per instance (JGroups only pod-to-pod, HTTPS from router, management from monitoring), so that other workloads cannot reach my instance's cache cluster. **Done:** policies created/owned by the CR; cluster traffic verified in e2e; cache mTLS evaluated and decided (ADR). [Plan](planning/sec-4-network-policies.md) · closes #7 | ✅ Done |
| **SEC.5** — As a cluster admin, I want the operator's ClusterRole narrowed to what it actually needs, so that a compromised operator pod has the smallest possible blast radius. **Done:** verbs audited per resource; unneeded ones dropped; trust boundary documented. [Plan](planning/sec-5-narrow-clusterrole.md) · closes #8 | ✅ Done |
| **SEC.6** — As a team admin, I want to pin my instance's image by digest, so that an upgrade is always an explicit CR change and never a silent re-pull of a moved tag. **Done:** digest form supported in `spec.version` (or `spec.image`); `PullAlways` + mutable-tag default revisited; docs updated. [Plan](planning/sec-6-image-digest-pinning.md) · closes #9 | ✅ Done |
| **SEC.7** — As a security engineer, I want admin and DB credentials to be accepted only as Secret references, so that no plaintext credential ever lands in a CR, Git repo, or StatefulSet spec. **Done:** CRD validation rejects inline `value` for password fields; migration note for existing CRs. [Plan](planning/sec-7-no-inline-credentials.md) · closes #10 | ✅ Done |
| **SEC.8** — As a platform engineer, I want CRD-level validation (CEL or webhook) for version strings, instances, and reference shapes, so that bad CRs fail at admission instead of at reconcile. **Done:** invalid CRs rejected with actionable messages; envtest coverage. [Plan](planning/sec-8-crd-validation.md) · closes #12 | ✅ Done |
| **SEC.9** — As a security engineer, I want production logging hygiene (no `--verbose` defaults, no development logger, secured metrics), so that logs and endpoints don't leak more than they must. **Done:** verbose flags opt-in; zap production config; metrics served securely by default. [Plan](planning/sec-9-logging-hygiene.md) · closes #13 | ✅ Done |

## Epic FIX — correctness

| Story | Status |
|---|---|
| **FIX.1** — As an operator of the operator, I want `HasSecretReference` to tolerate substitutions without a Secret ref, so that one malformed `KeycloakImport` cannot panic the controller for the whole cluster. **Done:** nil-safe; regression test with value-only substitution; fuzz-ish table over substitution shapes. [Plan](planning/fix-1-substitution-nil-panic.md) · closes #11 | ✅ Done |
| **FIX.2** — As a team admin, I want the Keycloak and KeycloakImport status to say not-ready while a pod or an import Job waits (for example for a missing Secret), so that GitOps health checks and automation do not act on an instance that is down. **Done:** `IsStatefulSetReady` compares ready replicas with the desired replicas and the observed generation; the StatefulSet watch reacts to ready→not-ready; an active import Job is not reported as success, and the Job is rebuilt when the pod template changes; envtest covers a pod stuck in `ContainerCreating`; the FEAT.1 e2e `oc wait` workaround is removed. Found in FEAT.1. [Plan](planning/fix-2-honest-readiness.md) | 🔨 In progress |
| **FIX.3** — As a team admin, I want each KeycloakImport to manage only its own import Job and to handle errors and content changes cleanly, so that an import in another namespace with the same name cannot overwrite my realm Secret or block my Job, a deleted import cleans up without errors, a transient API error is retried, and a content change does not kill a running import. **Done:** the Job and import Secret names include the import namespace, with a migration for existing ones (tenant-isolation surface; FIX.2 already scopes the Job lookup); the deletion branch returns after it removes the finalizer; a Job replaced after an import Secret change is created after the old one is gone, without an AlreadyExists error, and the import shows False until then; a Create on a cache that does not hold the new Job yet does not log an AlreadyExists error; a transient API error is retried (`HandleError` returns the error); a running import Job is not killed when the import content changes; envtest covers two same-name imports in two namespaces. Found in FIX.2. | 📝 Draft |

## Epic REL — releases

| Story | Status |
|---|---|
| **REL.1** — As a cluster admin, I want each release of the operator checked for a working OLM upgrade path, so that an update never strands my installation. **Done:** `make catalog-validate` and CI reject a channel that strands a released version; the rendered catalog passes `opm validate`; an install of the previous version upgrades to the candidate on OpenShift while a Keycloak stays up. [Plan](planning/rel-1-catalog-validation.md) · #28 | 🔨 In progress |

## Epic FEAT — team-requested capabilities

| Story | Status |
|---|---|
| **FEAT.1** — As a team admin, I want to mount keys of a Secret in my namespace as read-only files in the Keycloak container, so that features that read a file (e.g. a Kerberos keytab for SPNEGO) work without a custom image or a pod patch. **Done:** `spec.secretMounts` renders a read-only `subPath` mount; invalid paths and Secret references rejected at admission (envtest); OpenShift e2e proves Keycloak can read the file; README updated. [Plan](planning/feat-1-secret-mounts.md) | 🔨 In progress |

## Epic TEST — failure-mode coverage

| Story | Status |
|---|---|
| **TEST.1** — As an operator of the operator, I want every failure mode a team can trigger (missing substitution secrets, broken realm templates) to be covered by envtest, asserting both the behavior (nothing created) and the Ready condition message, so that error handling is a tested contract instead of a hope. **Done:** missing-secret and bad-template imports leave Ready=False with the documented message and create nothing; watch mappers (secret/RHBK/job → import requests) pinned by tests; ServiceMonitor creation asserted. [Plan](planning/test-1-negative-paths.md) · closes #27 | ✅ Done |

## Epic DX — developer experience

| Story | Status |
|---|---|
| **DX.1** — As a contributor, I want a `make verify` umbrella target (fmt · vet · build · lint · test) and an edit-hook that runs it, so that "done but unverified" cannot exist. **Done:** target exists, CI uses it, hook wired in `hack/`. [Plan](planning/dx-1-make-verify.md) · closes #17 | ✅ Done |
| **DX.2** — As a new user, I want the README to describe what this operator actually is (not kubebuilder scaffolding), so that teams can evaluate and adopt it. **Done:** README covers purpose, comparison to official RHBK operator, CR examples, install. | 📝 Draft |
| **DX.3** — As a release owner, I want an e2e suite that anyone can run on an OpenShift cluster and a gate that needs a green run, so that a release does not ship on unit tests only. **Done:** the harness fails fast and restores the cluster settings it changes; `docs/e2e.md` lists the prerequisites; a new catalog version without a recorded green run fails CI; one full run on OpenShift is recorded. [Plan](planning/dx-3-e2e-harness.md) · #21, #29 | 🔨 In progress |
