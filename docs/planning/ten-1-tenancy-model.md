# TEN.1 — per-team instance model: documented and hardened

Story: `docs/roadmap.md` TEN.1 (👍 Approved 2026-11-28). Driver: issue #14
(5 teams share upgrade coordination pain; the architecture already supports
per-team instances — what's missing is making it safe and documented).

## Why (one paragraph)

The operator is cluster-scoped, `Keycloak` is namespaced, `spec.version` is
per-CR: one instance per team namespace with independent upgrades works
mechanically today. The isolation prerequisites have landed — SEC.1 (import
authorization, #4) and SEC.4 (NetworkPolicies, #7) — so what remains is the
written contract (tenancy model, DB rule, footprint, runbook, pull secret,
the trade-off stated openly) and proof that one team's upgrade touches
nothing of another's.

## Governing constraints

- Invariant 2 (tenant isolation is load-bearing) — the doc names the
  boundary (namespace) and its current limits (`app: rhbk` selector scope,
  operator SA privileges per OPERATOR.md).
- Invariant 4 (honesty) — the story's Done line includes live e2e; that
  clause is NOT met here (no cluster) and stays open via #23/#24. The story
  stays 🔨 In progress until those land; this plan covers everything else.

## Design

- `docs/tenancy.md` (new): the model (namespace-per-team), the hard DB rule
  (one PostgreSQL per instance, never shared across versions — Keycloak
  migrates its schema on upgrade), resource footprint (~2Gi+/replica by
  default sizing), the upgrade runbook (bump `spec.version` — digest form —
  in the team's GitOps repo; only that StatefulSet rolls), registry pull
  secret per namespace, isolation guarantees (SEC.1/SEC.4) and their
  limits, and the trade-off: memory/DB footprint bought upgrade
  independence, deliberately.
- README links the doc from the product-direction paragraph.
- envtest (`internal/controller`): two instances in two fresh namespaces on
  different versions reconcile to StatefulSets pinned to their own images;
  upgrading one (version bump + reconcile) changes only its StatefulSet —
  the other's is byte-identical (resourceVersion unchanged).

## Tests (red first)

The two-instance envtest above — new spec; red against a regression that
couples instances (e.g. cluster-scoped name collisions), the written
contract for #23/#24 to extend on a live cluster.

## Out of scope

Live upgrade e2e (#23) and multi-namespace isolation e2e (#24) — require a
real cluster; per-instance pod labels (StatefulSet selector immutability,
noted in SEC.4); automated PostgreSQL provisioning.

## Done means (this slice)

`docs/tenancy.md` committed and linked; envtest independence spec green;
`make verify` green; TEN.1 stays 🔨 In progress with the e2e clause tracked
by #23/#24; closes #14 (its e2e bullet lives in those issues).
