# TEST.1 — negative-path / failure-mode envtest coverage

Story: `docs/roadmap.md` TEST.1 (👍 Approved 2026-11-28). Driver: issue #27
(every test was happy-path; HandleError/Ready=False paths asserted nowhere).

## Why (one paragraph)

Error handling that no test observes is a hope, not a contract: a team whose
import references a missing secret deserves Ready=False with an actionable
message and *no* half-created resources, and nothing pinned that behavior.
Since the issue was filed, several items are already covered elsewhere —
the cross-namespace denial (SEC.1), bad-CR admission (SEC.8), and the
substitution panic regression (FIX.1). This story closes what remains.

## Governing constraints

- Invariant 4 (honest status) — the assertions are exactly that invariant,
  executed: Ready reflects observed state, messages are actionable.
- Invariant 3 — failure paths must leave no orphaned resources.

## Design — remaining gaps, all envtest in `internal/controller`

1. Import whose substitution references a **nonexistent secret** →
   Ready=False, message "Realm secret not ready", no import secret and no
   job in the target namespace.
2. Import whose realm JSON references an **undefined variable**
   (`%.MISSING%`, `missingkey=error`) → same contract.
3. **Watch mappers** `handleSecretChanged` / `handleRHBKChanged` /
   `handleJobChanged`: direct calls against envtest state pin that an
   owner-labeled or referenced secret, the target Keycloak, and an
   owner-labeled job each map to the import's request — and that unrelated
   objects map to nothing.
4. **ServiceMonitor**: creation + ownership asserted in the Keycloak
   reconcile It (was asserted nowhere).

No production code changes expected; if a test exposes a defect, that fix is
its own commit citing this story.

## Tests (red first)

The four items above — each written before confirming the behavior, red
where the assertion fails today (items 1–3 are new specs: "red" means they
fail if the contract regresses; item 4 red-checks against a removed builder).

## Out of scope

e2e failure modes on a live cluster (#21/#23/#24); malformed-JSON admission
validation (CEL can't parse JSON — recorded in SEC.8); operator-RBAC runtime
failures (SEC.5 audit).

## Done means

New specs green; `make verify` green; roadmap TEST.1 ✅; closes #27 with a
note mapping each original bullet to the story/test that now covers it.
