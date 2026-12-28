# SEC.7 — credentials only as Secret references

Story: `docs/roadmap.md` SEC.7 (👍 Approved 2026-11-28). Driver: issue #10
(admin and DB credentials accepted as inline plaintext values in the CR).

## Why (one paragraph)

`spec.admin.password` and `spec.database.password` are `SecretOption`s, so a
plaintext `value:` is accepted today. CRs live in Git and in etcd, get
printed by `kubectl get -o yaml`, and land in backups — an inline credential
leaks in all four places, and invariant 1 (secrets by reference) exists
precisely to prevent that. The samples already use Secret refs; only the
schema still permits the insecure form.

## Governing constraints

- CLAUDE.md invariant 1 (secrets by reference) — this story enforces it at
  admission instead of convention.
- Invariant 5 — only the two password fields change; `host`/`port`/`user`
  and generic import substitutions keep accepting inline values (they are
  not credentials; the import substitution shape is FIX.1 territory).
- SEC.8 (#12) owns broad CRD validation; this story deliberately ships only
  the credential rule so the migration story stays small.

## Design

- `api/v1alpha1/keycloak_types.go`: field-level CEL marker on
  `AdminUser.Password` and `PostgresDatabase.Password`:
  `+kubebuilder:validation:XValidation:rule="!has(self.value)",message="...credentials must be a secret reference (secret:), not an inline value"`.
  An empty/absent object stays valid (backward compatible with CRs that
  never set admin); only a non-empty inline `value` is rejected.
- `make manifests` regenerates the CRD YAML.
- Migration note (PR/release): move any inline password into a Secret and
  reference it — the samples show the shape.
- NOT changing: `SecretOption` type shape, username/user/host/port fields,
  `KeycloakImport` substitutions, controller code.

## Tests (red first)

- `internal/controller/keycloak_controller_test.go`: new It — a `Keycloak`
  with `admin.password.value` set is rejected at admission with a message
  naming the secret-reference requirement; same for
  `database.password.value`. Red today (both are accepted).
- Existing envtest fixture uses an inline DB password — switching it to a
  Secret reference is part of the green step and proves the migration path.

## Out of scope

CEL/webhook validation for version strings and reference shapes (SEC.8);
rejecting inline DB `user`/`host`/`port` (not credentials); import
substitution hardening.

## Done means

Inline password values rejected at admission (envtest proof); secret-ref
flow untouched and green; `make test` + `make lint` green; CRD YAML
regenerated; roadmap SEC.7 ✅ with plan link; closes #10 with migration note.
