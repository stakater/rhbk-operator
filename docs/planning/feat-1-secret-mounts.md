# FEAT.1 — Mount Secret keys as files in the Keycloak container

Story: `docs/roadmap.md` FEAT.1 (👍 Approved 2026-12-05). Driver: a team needs
Kerberos (SPNEGO) login. Keycloak's Kerberos provider takes a keytab **file
path**; the team keeps the keytab in a Secret and wants it at
`/etc/krb5.keytab`.

## Why (one paragraph)

The operator rebuilds the whole pod template on every reconcile
(`RHBKStatefulSet.Build`), so a hand patch on the StatefulSet is reverted, and
`additionalOptions` only injects env vars. A file-based Keycloak feature
(keytab, `krb5.conf`) is impossible today without a custom image.

## Governing constraints

- Invariant 1 (secrets by reference): the CR names a Secret and key; the
  kubelet mounts it. The operator never reads the value — no RBAC or watch
  change.
- Invariant 2 (tenant isolation): `SecretKeyRef` has no namespace field, and a
  pod mounts only Secrets from its own namespace. But any realm on the
  instance can reference a mounted file, including realms imported from
  namespaces in `realmImportPolicy` — e.g. a Kerberos user-storage component
  with `keyTab: /etc/krb5.keytab`. Owners who mount a keytab should not allow
  untrusted import namespaces. State this in the PR security section.
- Invariant 4 (honest status): a StatefulSet does not validate its pod
  template, so a bad mount would only fail at pod creation. Bad paths and
  Secret references therefore fail at admission.
- Invariant 5 (no silent widening): Secret sources only; no pod template
  override (it could undo SEC.3). Status bugs found on the way are filed, not
  fixed here (see Out of scope).

## Design

`api/v1alpha1/keycloak_types.go` — `KeycloakSpec.SecretMounts []SecretMount`
(`listType=map` keyed by `mountPath`, `MaxItems=16`):

```go
type SecretMount struct {
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^(/([^/.][^/]*|\.[^/.][^/]*|\.\.[^/]+))+$`
	// +kubebuilder:validation:XValidation:rule="!['/mnt/certificates', '/opt/keycloak/providers', '/conf/truststores', '/mnt/realm-import', '/var/run/secrets/kubernetes.io/serviceaccount'].exists(p, self == p || self.startsWith(p + '/') || p.startsWith(self + '/'))",message="mountPath must not be at, under or above a reserved mount: ..."
	MountPath string `json:"mountPath"`
	Secret SecretKeyRef `json:"secret"`
}

type SecretKeyRef struct {
	Name string `json:"name"` // DNS-1123 subdomain, MaxLength=253
	Key  string `json:"key"`  // ^\.?[-_a-zA-Z0-9][-._a-zA-Z0-9]*$, MaxLength=253
}
```

- The `mountPath` pattern accepts only absolute, normalized paths (no `/`,
  empty, `.` or `..` segments). The CEL rule reserves the operator's mounts,
  the import Job's mount and the service account directory. The kubelet makes
  the operator's relative `conf/truststores` absolute from `/`, so the
  reserved path is `/conf/truststores`. It is a guard against mistakes, not a
  security control. `MaxItems`/`MaxLength` keep the CEL cost in budget.
- `SecretKeyRef` replaces `v1.SecretKeySelector`: `optional` with `subPath`
  makes the kubelet mount an empty directory, and the upstream type accepts
  an empty name or a `..` key that the Pod API later rejects.

`internal/resources/rhbk/statefulset.go` — per entry `i`, `DecorateVolume`
adds Secret volume `secret-mount-<i>` (one item key→key, `defaultMode: 0440`);
`DecorateVolumeMounts` adds `{mountPath, subPath: key, readOnly: true}`.
`subPath` keeps the rest of `/etc` visible. `0440` is group-read: on OpenShift
the restricted-v2 `fsGroup` owns the file. The realm import Job copies the pod
template, so it gets the same files.

Missing Secret or key: default Kubernetes behavior, by decision (2026-12-05).
The pod waits in `ContainerCreating` (`FailedMount`) and starts when the Secret
appears. With `instances: 1` Keycloak is down until then. A corrected name or
key does not replace the stuck pod (`OrderedReady`); delete the pod. Any
change to `secretMounts` restarts the pods; a changed Secret reaches a pod only
after a restart.

Not changing: RBAC, watches, securityContext, init container, reconciler flow.

## Tests (red first)

envtest, `internal/controller/keycloak_secret_mounts_test.go` (apart from
`keycloak_controller_test.go`, which SEC.3 edits). Mounts are resolved to
*path → Secret, key, mode, read-only*, so tests pin behavior, not names.

1. Renders: no entries → no Secret files (upgrade causes no rollout); keytab +
   `krb5.conf` → both files, `0440`, read-only.
2. Rejects every path the builder mounts — paths come from the rendered
   StatefulSet, so a new operator mount cannot slip past the CEL rule.
   Proven: with the old `/opt/keycloak/conf/truststores` entry it fails.
3. Rejects at admission: relative path, empty segment, `..` segment, under /
   above an operator mount, import Job mount, service account directory,
   duplicate `mountPath`, empty Secret name, invalid key.
4. Accepts a path that only shares a prefix with an operator mount.

e2e (OpenShift), `test/e2e/e2e_rhbk_instance_test.go`: the instance is applied
**before** the keytab Secret; the test waits for `FailedMount` naming the
Secret, applies it, and the admin login proves recovery. A new It reads
`/etc/krb5.keytab` with `oc exec` (readable under restricted-v2). The
`[keycloak] rhbk_instance` snapshot gains `secretMounts` (and SEC.1's
`realmImportPolicy`, missing since SEC.1).

## Out of scope

- ConfigMap sources — put `krb5.conf` in a Secret key.
- Restart on Secret change — later, Stakater Reloader with
  `--reload-strategy=annotations` (the builder keeps pod template annotations).
- Status during a failed mount: `IsStatefulSetReady` treats an empty status
  as ready and the StatefulSet watch ignores ready→not-ready, so the CR can say
  Ready while the pod waits for a Secret. Pre-existing; separate FIX story.
- Kerberos realm configuration; `rhbk-instance` chart pass-through; release.

## Done means

Tests 1–4 green (`make test`), `make lint` clean, `make manifests generate`
no diff; e2e green on OpenShift or reported as not run; README, sample and
roadmap FEAT.1 ✅. Upgrade: additive optional field; existing CRs render the
same template.
