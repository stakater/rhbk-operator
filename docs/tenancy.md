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
| Registry | Each team namespace needs access to `registry.redhat.io`: the cluster pull secret, or a secret linked to the default ServiceAccount (`oc secrets link default <secret> --for=pull`). |

## Resource expectations

Default sizing requests ~1.7Gi / limits 2Gi memory **per replica** (see
`spec.sizing` to compute from load: logins/sec, grants/sec). Two replicas is
the sensible floor for availability. Budget roughly **4Gi+ per team**, plus
a PostgreSQL. That footprint is the price of upgrade independence — paid
deliberately: coordinating N teams onto one shared instance's upgrade
window cost more than the memory does.

## Upgrade runbook (per team)

An upgrade is a maintenance event with downtime. Keycloak migrates the
database schema when the new version starts, and two versions must not use one
database at the same time. The StatefulSet replaces one pod at a time, so with
two or more replicas the old version still serves while the new one migrates.

1. Pick the target RHBK release and its image digest
   (`skopeo inspect docker://registry.redhat.io/rhbk/keycloak-rhel9:<tag>`).
2. Plan a maintenance window.
3. Set `spec.instances: 1`. Wait until only one Keycloak pod is left.
4. Back up the database. The schema migration is not reversible.
5. Set `spec.version: "<tag>@sha256:<digest>"`. The old pod stops before the
   new pod starts.
6. Wait until the `Keycloak` is ready, and test a login.
7. Set `spec.instances` back to the old number.

Other teams' instances, imports and networks do not change.

### Rollback

If the new version has started, a change of `spec.version` is not enough: the
schema can already be migrated.

1. Stop the pods: `oc scale statefulset/<name> --replicas=0`. The CR cannot do
   this, because `spec.instances` has a minimum of 1. Do not change the CR until
   step 3: each change makes the operator start the pods again.
2. Restore the database backup.
3. Set `spec.version` back to the old value. The operator starts the pods again.

If the new pod never started (for example, a wrong digest), set `spec.version`
back and delete the stuck pod: the StatefulSet does not replace it by itself.

This runbook has not been run on a live cluster yet.

## Isolation guarantees — and their limits

- **Realm imports**: cross-namespace imports are denied unless your CR
  allows the source namespace (SEC.1, envtest-enforced).
- **Network**: a per-instance NetworkPolicy admits JGroups (7800, 57800) only from
  your namespace's RHBK pods, HTTPS only from the router, management only
  from monitoring (SEC.4, ADR 0001). Requires a NetworkPolicy-enforcing CNI
  (OpenShift OVN-Kubernetes: yes).
- **Pods**: restricted securityContext (SEC.3); provider JARs verified
  against a required sha256 (SEC.2).
- **Limits to know about**: do not run two instances in one namespace. The
  Services, JGroups discovery and the NetworkPolicy all select `app: rhbk`, so
  the Route of one instance also sends traffic to the pods of the other. And
  the operator's ServiceAccount can read Secrets cluster-wide by design (see
  [OPERATOR.md](../OPERATOR.md) for the trust boundary).

## Verification status (honest)

Control-plane upgrade independence (two instances, two namespaces, two
versions; one upgrade touches only its own StatefulSet) is pinned by
envtest. **Live-cluster proof** — real pods, real rolling update, real
JGroups/network behavior — is tracked by #23 (upgrade e2e) and #24
(multi-instance isolation e2e) and has not yet run.
