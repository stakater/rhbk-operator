# SEC.4 — per-instance NetworkPolicies

Story: `docs/roadmap.md` SEC.4 (👍 Approved 2026-11-28). Driver: issue #7
(JGroups/Infinispan clustering port reachable from any pod in the cluster).

## Why (one paragraph)

The JGroups discovery/transport port (7800) on RHBK pods is reachable from
every pod in the cluster: any workload can attempt to join or disturb the
Infinispan cache cluster that carries sessions and auth state. The HTTPS and
management ports are likewise wide open at the network layer. In the
per-team model (one instance per namespace), network isolation between
tenants is load-bearing, not optional.

## Governing constraints

- CLAUDE.md invariant 2 (tenant isolation) — this change *is* the isolation;
  the JGroups rule must only admit the instance's own namespace peers.
- Invariant 3 (idempotent, owner-scoped) — policy created via
  `CreateOrUpdate` with a controller reference; deleted with the CR by GC.
- "OpenShift awareness is explicit, in the builders" — router/monitoring
  namespace selectors use the standard OpenShift policy-group labels, inside
  the builder.
- ADR 0001 (new) — cache mTLS evaluated and decided: NetworkPolicy now,
  JGroups mTLS deferred.

## Design

- New `internal/resources/rhbk/networkpolicy.go`, builder
  `RHBKNetworkPolicy` (same shape as `RHBKService`), name `<cr>-rhbk`:
  - `podSelector: {app: rhbk}` — the pod template's labels. Finer
    per-instance selection would need a new pod label; the StatefulSet
    selector is immutable and the tenancy model is namespace-per-team, so
    namespace-scoped `app: rhbk` is the honest boundary today (noted for
    TEN.1).
  - `policyTypes: [Ingress]` (egress untouched: DB/JAR downloads/DNS keep
    working).
  - Rule 1: ports 7800/TCP and 57800/TCP (JGroups failure detection) from pods with `app: rhbk` in the same namespace
    only (JGroups pod-to-pod).
  - Rule 2: port 8443/TCP from namespaces labeled
    `policy-group.network.openshift.io/ingress: ""` (the OpenShift router) or
    `policy-group.network.openshift.io/host-network: ""` (a HostNetwork router).
  - Rule 3: port 9000/TCP from namespaces labeled
    `network.openshift.io/policy-group: monitoring` (Prometheus).
  - Kubelet probes are not blocked: OpenShift's OVN-Kubernetes admits
    kubelet health checks regardless of NetworkPolicy.
- `internal/controller/keycloak_controller.go`: create/update after the
  discovery service; new RBAC marker
  `networking.k8s.io,resources=networkpolicies,verbs=get;list;watch;create;update`.
- `docs/adr/0001-jgroups-isolation-networkpolicy-not-mtls.md`: decision
  record (NetworkPolicy now; cache mTLS deferred with rationale).
- `make manifests` regenerates the ClusterRole.
- NOT changing: labels on existing pods/selectors, Services, Route, egress.

## Tests (red first)

- `internal/resources/rhbk/networkpolicy_test.go` (new, unit): `Build()`
  pins selector, policyTypes, and the three rules (ports, peers); owner ref
  set.
- `internal/controller/keycloak_controller_test.go`: new It — reconcile
  creates the NetworkPolicy with the JGroups rule scoped to same-namespace
  `app: rhbk` pods and an owner reference (red: no policy exists today).

## Out of scope

- Live traffic verification (story Done line: "cluster traffic verified in
  e2e") — needs a real cluster; deferred to the #21 e2e lane, stated in the
  PR.
- JGroups/Infinispan mTLS — evaluated and deferred in ADR 0001.
- Egress restriction (DB-only egress would break provider downloads and
  OIDC federation; wants its own story).
- Per-instance pod labels (StatefulSet selector immutability) — TEN.1.

## Done means

Policy created/owned per CR; unit + envtest coverage red→green; ADR 0001
committed; `make test` + `make lint` green; manifests regenerated (RBAC);
roadmap SEC.4 ✅ with plan link; closes #7 with the e2e-verification caveat
recorded.
