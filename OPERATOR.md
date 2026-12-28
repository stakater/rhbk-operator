# Operating the operator

## Trust boundary and RBAC

The operator runs with a ClusterRole that is kept at the audited minimum —
every verb maps to a code path, the audit lives in
[docs/planning/sec-5-narrow-clusterrole.md](docs/planning/sec-5-narrow-clusterrole.md),
and `internal/controller/rbac_policy_test.go` pins the generated
`config/rbac/role.yaml` so any widening fails tests until it is justified.

**The sharp edge is Secrets.** The operator can `get/list/watch/create/update/delete`
Secrets in **every namespace**. This is by design, not an accident:

- `KeycloakImport` substitutions reference Secrets in the
  team's own namespace; the operator reads them and materializes the import
  secret next to the target instance.
- The manager's cache only *watches* Secrets labeled
  `rhbk.stakater.com/watched=true` (`cmd/main.go`), which bounds what the
  operator reacts to — but it does not bound what the service account *may*
  read. The operator also reads through this cache, so a substitution Secret
  **must** have this label. Without it, the import stays at "Realm secret not
  ready".

Consequences for cluster admins:

- Treat the operator's ServiceAccount as **cluster-privileged**: anyone who
  can run workloads as that SA, or mutate the operator Deployment, can read
  any Secret in the cluster.
- The import authorization gate (SEC.1, `spec.realmImportPolicy`) controls
  which *namespaces* may import into an instance; it does not narrow the
  operator's own credentials.
- If cross-namespace imports are ever dropped, the secrets grant can shrink
  to per-namespace Roles — that trade-off is recorded in the SEC.5 plan.

## Workload posture

- RHBK pods and import jobs run with a restricted securityContext
  (runAsNonRoot, seccomp RuntimeDefault, all capabilities dropped, no
  privilege escalation); UIDs come from the namespace range (OpenShift).
- Each instance is isolated by a NetworkPolicy: JGroups (7800, 57800) only from the
  instance's own namespace pods, HTTPS (8443) only from the router,
  management (9000) only from monitoring (see ADR 0001 for the cache-mTLS
  decision).
- Provider JARs are verified against a required `sha256` before they reach
  the classpath; the init container fails closed.
- Pin `spec.version` by digest in production (`26.0-6@sha256:…`) so upgrades
  happen only on explicit CR changes.
