# SEC.5 — narrow the operator ClusterRole

Story: `docs/roadmap.md` SEC.5 (👍 Approved 2026-11-28). Driver: issue #8
(ClusterRole grants cluster-wide CRUD on all Secrets, plus assorted verbs
nothing uses).

## Why (one paragraph)

A compromised operator pod holds the union of every `+kubebuilder:rbac`
marker, cluster-wide. Verbs nothing in the code exercises (delete on
servicemonitors, create/delete on the CRs themselves, patch everywhere) are
pure blast radius. The secrets grant is the sharpest edge and cannot be
namespace-scoped away (imports read team-namespace secrets by design), so it
must be minimal, justified, and documented as a trust boundary.

## Audit (what the code actually does)

| Resource | Used verbs (evidence) | Dropped |
|---|---|---|
| keycloaks | get;list;watch (reconcile reads; `Status().Update` is the status subresource) | create;update;patch;delete |
| keycloaks/status | get;update | patch |
| keycloaks/finalizers | update — required by OpenShift's OwnerReferencesPermissionEnforcement for `blockOwnerDeletion` on owned objects | — |
| keycloakimports | get;list;watch;update (finalizer add/remove via `Update`) | create;patch;delete |
| keycloakimports/finalizers | none: no object has a `KeycloakImport` as owner, and the finalizer changes through the main resource | update |
| keycloakimports/status | get;update | patch |
| statefulsets (keycloak ctrl) | get;list;watch;create;update (`CreateOrUpdate`) | patch;delete |
| statefulsets (import ctrl) | get;list;watch;update (`rolloutChanges`) | — |
| services | get;list;watch;create;update | — (already minimal) |
| routes | get;list;watch;create;update | — |
| routes/custom-host | get;create;update (spec.host set when `networkOptions.hostname` used) | delete |
| servicemonitors | get;list;watch;create;update (`CreateOrUpdate`; no Delete call) | delete |
| networkpolicies | get;list;watch;create;update | — (added minimal in SEC.4) |
| jobs | get;list;watch;create;delete (`Create`, foreground `Delete`; never updated) | update |
| secrets | get;list;watch;create;update;delete — all exercised: read realm/substitution secrets, create/update the import secret, delete it on cleanup | none (trust boundary, documented) |

**Known limit.** OpenShift's OwnerReferencesPermissionEnforcement also asks for
`delete` on an object when an update changes its `ownerReferences`. So the
operator cannot adopt a StatefulSet, ServiceMonitor, Service, Route or
NetworkPolicy that has no owner, for example after a delete of the `Keycloak`
with `--cascade=orphan`. Delete the orphaned object; the operator creates it
again.

## Governing constraints

- CLAUDE.md "Narrow RBAC" — every verb needs a caller; this story removes
  the ones without.
- Invariant 5 — behavior unchanged; only permissions shrink. Anything that
  turns out to need a dropped verb is a bug surfaced, not silently re-added.

## Design

- Trim the `+kubebuilder:rbac` markers in both controllers to the audit
  table; `make manifests` regenerates `config/rbac/role.yaml`.
- `internal/controller/rbac_policy_test.go` (new): parses
  `config/rbac/role.yaml` and pins, per resource, the exact verb set — and
  that no rule uses wildcards. Future widenings fail the test and must be
  justified in the diff.
- Trust boundary documented in `OPERATOR.md`: the operator can read and
  write Secrets in every namespace by design (imports reference team
  secrets); the cache only watches secrets labeled
  `rhbk.stakater.com/watched=true`, but direct GETs are unrestricted — teams
  must treat the operator SA as cluster-privileged.

## Tests (red first)

The pinning test above, written against the *target* table — red today
(role.yaml still carries the unused verbs), green after regeneration.

## Out of scope

Namespace-scoping the secrets grant (impossible with cross-namespace imports
by design; revisit only if imports become same-namespace-only); splitting
into per-namespace Roles via OLM; leader-election RBAC (kubebuilder
scaffolding, untouched).

## Done means

Markers trimmed; role.yaml regenerated; pinning test green; trust boundary
in OPERATOR.md; `make test` + `make lint` green; roadmap SEC.5 ✅; closes #8.
