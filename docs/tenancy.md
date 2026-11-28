# Tenancy model — one RHBK instance per team

The operator is **cluster-scoped**; `Keycloak` CRs are **namespaced**;
`spec.version` is **per-CR**. That combination is the product: every team
runs its own instance in its own namespace and upgrades on its own
schedule, with no cross-team coordination. (Story TEN.1, issue #14.)

## The model

| Decision | Rule |
|---|---|
| Namespace | One team = one namespace = one `Keycloak` CR. The namespace is the tenant boundary. |
| Database | **One PostgreSQL per instance — never shared across instances or versions.** Keycloak migrates its schema on upgrade; two versions against one database corrupt each other. |
| Version | `spec.version` per CR, digest-pinned in production (`26.0-6@sha256:…`) so an upgrade is always an explicit CR change (SEC.6). |
| Realms | Imported via `KeycloakImport`, usually from the same namespace. Cross-namespace import requires the *instance owner's* opt-in (`spec.realmImportPolicy.allowedNamespaces`, SEC.1). |
| Registry | Each team namespace needs the `registry.redhat.io` pull secret (link it to the default ServiceAccount or reference it in the namespace's secrets). |

## Resource expectations

Default sizing requests ~1.7Gi / limits 2Gi memory **per replica** (see
`spec.sizing` to compute from load: logins/sec, grants/sec). Two replicas is
the sensible floor for availability. Budget roughly **4Gi+ per team**, plus
a PostgreSQL. That footprint is the price of upgrade independence — paid
deliberately: coordinating N teams onto one shared instance's upgrade
window cost more than the memory does.

## Upgrade runbook (per team)

1. Pick the target RHBK release and its image digest
   (`skopeo inspect docker://registry.redhat.io/rhbk/keycloak-rhel9:<tag>`).
2. Bump `spec.version: "<tag>@sha256:<digest>"` in your GitOps repo.
3. Merge. Only **your** StatefulSet rolls (partition-0 rolling update);
   Keycloak migrates **your** database schema on first start.
4. Nothing else in the cluster changes — other teams' instances, imports
   and networks are untouched.

Rollback is the same change in reverse **only if the schema migration has
not run**; after that, restore the database backup first (take one before
every upgrade — Keycloak schema migrations are not reversible).

## Isolation guarantees — and their limits

- **Realm imports**: cross-namespace imports are denied unless your CR
  allows the source namespace (SEC.1, envtest-enforced).
- **Network**: a per-instance NetworkPolicy admits JGroups (7800) only from
  your namespace's RHBK pods, HTTPS only from the router, management only
  from monitoring (SEC.4, ADR 0001). Requires a NetworkPolicy-enforcing CNI
  (OpenShift OVN-Kubernetes: yes).
- **Pods**: restricted securityContext (SEC.3); provider JARs verified
  against a required sha256 (SEC.2).
- **Limits to know about**: the pod selector scope is `app: rhbk` within
  the namespace — don't run two instances in one namespace expecting
  network isolation *between them*; and the operator's ServiceAccount can
  read Secrets cluster-wide by design (see
  [OPERATOR.md](../OPERATOR.md) for the trust boundary).

## Verification status (honest)

Control-plane upgrade independence (two instances, two namespaces, two
versions; one upgrade touches only its own StatefulSet) is pinned by
envtest. **Live-cluster proof** — real pods, real rolling update, real
JGroups/network behavior — is tracked by #23 (upgrade e2e) and #24
(multi-instance isolation e2e) and has not yet run.
