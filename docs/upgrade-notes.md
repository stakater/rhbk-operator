# Upgrade notes

Steps that a team must do because of a change in the operator or its CRDs.

## Unreleased

- **The operator upgrade restarts the Keycloak pods.** The pods get new
  security settings, so each instance rolls once, one pod at a time, directly
  after the operator upgrade. An instance with one replica is not available
  during its restart. Upgrade the operator in a maintenance window, or set
  `spec.instances: 2` or more before the upgrade.
- **`spec.providers[].sha256` (SEC.2).** Set the digest of each provider JAR
  directly after the operator upgrade (`sha256sum <file>.jar`). Before the
  upgrade it has no effect: the old CRD drops the field. Until it is set, the
  running pods stay as they are, the operator does not change the StatefulSet,
  and the `Keycloak` shows not ready with "sha256 is required". A later release
  makes the field required in the CRD.
- **`spec.providers[].name` (SEC.2).** The name must be a plain file name
  (letters, digits, `.`, `_`, `+`, `-`). Rename other names before the upgrade.
- **NetworkPolicy (SEC.4).** Each instance gets a NetworkPolicy. HTTPS (8443)
  is open only for the OpenShift router, so an application in the cluster must
  use the Route host, not the Service. A team that needs the Service adds its
  own NetworkPolicy: policies add up.
- **Passwords only from a Secret (SEC.7).** Before the upgrade, move
  `spec.admin.password.value` and `spec.database.password.value` into a Secret
  and use `secret:`. The old CRD accepts it already. If you skip this, the API
  server on Kubernetes 1.29 (OpenShift 4.16) or older rejects each status
  update of that `Keycloak`; newer versions reject only new inline values.
- **`--verbose` is off (SEC.9).** `kc.sh` no longer prints stack traces when a
  command fails, for example in an import job. Set `spec.verbose: true` for them.
- **More checks in the CRDs (SEC.8).** Correct these before the upgrade, also
  because of the status problem in SEC.7: `instances: 0`; a `value` and a
  `secret` on the same field; an empty database `host`, `port`, `user` or
  provider `url`; a substitution or additional option with neither `value` nor
  `secret`; an uppercase digest in `version`.
