# SEC.8 — CRD-level validation (CEL, no webhook)

Story: `docs/roadmap.md` SEC.8 (👍 Approved 2026-11-28). Driver: issue #12
(bad CRs fail at reconcile instead of admission).

## Why (one paragraph)

Beyond required/default markers the CRDs validate nothing: `version` is a
free string, `instances` may be 0 or negative, `SecretOption`/
`SecretOptionVar` accept both or neither of `value`/`secret` (the "neither"
shape is what panicked the controller before FIX.1), and import target
name/namespace may be empty. Misconfigurations surface as reconcile errors
with poor feedback; admission is the right enforcement point and CEL needs
no webhook infrastructure.

## Governing constraints

- Invariant 4 (honest status) — admission rejection with an actionable
  message beats a reconcile loop error.
- SEC.7 stays intact: its credential rules remain; this story adds shape
  rules around them.
- Invariant 5 — CEL only; a webhook is a separate story if a rule ever
  exceeds CEL's reach (e.g. parsing `spec.json`).

## Design (all in `api/v1alpha1`, CRDs regenerated)

- `Version`: pattern `^(sha256:[a-f0-9]{64}|[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}(@sha256:[a-f0-9]{64})?)$`
  (tag, tag@digest, bare digest — matches SEC.6's `ImageReference`).
- `Instances`: `Minimum=1`.
- `SecretOption` (type-level): `!(has(self.value) && has(self.secret))` —
  never both; "neither" stays legal here because optional fields
  (admin password) rely on it.
- `PostgresDatabase.Host/Port/User` and `Provider.URL`: a non-empty value or
  a secret — required wiring must actually be wired. `Password`: `has(self.secret)`
  (with SEC.7's no-inline rule this makes the DB password a real secret
  reference, not `{}`).
- `SecretOptionVar` (type-level): not-both, plus
  `has(self.value) || has(self.secret)` — the "neither" substitution shape
  (FIX.1's panic input) is now rejected at admission. An explicit
  `value: ""` stays legal, so `Value` is a pointer: with `omitempty` on a
  string, the operator's own update would drop it and be rejected.
- `KeycloakInstance.Name/Namespace`: `MinLength=1`.
- NOT validating `spec.json` as JSON — CEL cannot parse JSON; honest gap,
  webhook story if it ever matters.

## Tests (red first)

envtest tables (the CRD YAML is what envtest serves, so these pin the real
contract):
- `keycloak_controller_test.go`: rejected — bad version string, `instances:
  0`, DB host with both value+secret, DB password `{}`; accepted — digest
  version (existing Its cover the happy tag path).
- `keycloakimport_controller_test.go`: rejected — substitution with neither
  value nor secret, empty instance name.

## Out of scope

Validating webhook; `spec.json` JSON-ness; cross-field rules between CRs
(SEC.1 handles import authorization at reconcile).

## Done means

Invalid CRs above rejected with actionable messages (envtest proof);
existing valid fixtures unchanged; `make test` + `make lint` green; CRDs
regenerated; roadmap SEC.8 ✅; closes #12.
