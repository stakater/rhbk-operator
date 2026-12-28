# Upgrade notes

Steps that a team must do because of a change in the operator or its CRDs.

## Unreleased

- **`spec.providers[].sha256` (SEC.2).** Set the digest of each provider JAR
  directly after the operator upgrade (`sha256sum <file>.jar`). Before the
  upgrade it has no effect: the old CRD drops the field. Until it is set, the
  running pods stay as they are, the operator does not change the StatefulSet,
  and the `Keycloak` shows not ready with "sha256 is required". A later release
  makes the field required in the CRD.
- **`spec.providers[].name` (SEC.2).** The name must be a plain file name
  (letters, digits, `.`, `_`, `+`, `-`). Rename other names before the upgrade.
