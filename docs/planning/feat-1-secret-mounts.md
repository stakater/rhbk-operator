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
  Secret references therefore fail at admission. One exception: a path that is
  a directory in the image (e.g. `/etc`) passes, and the container does not
  start; the field doc says so. A deny-list of image directories would never
  be complete.
- Invariant 5 (no silent widening): Secret sources only; no pod template
  override (it could undo SEC.3). Status bugs found on the way get their own
  story, not a fix here (see Out of scope).

## Design

`api/v1alpha1/keycloak_types.go` — `KeycloakSpec.SecretMounts []SecretMount`
(`listType=map` keyed by `mountPath`, `MaxItems=16`, and a CEL rule that no
`mountPath` is under another, because a file cannot hold a mount):

```go
type SecretMount struct {
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^(/([^/.][^/]*|\.[^/.][^/]*|\.\.[^/]+))+$`
	// +kubebuilder:validation:XValidation:rule="!['/mnt/certificates', '/opt/keycloak/providers', '/conf/truststores', '/mnt/realm-import', '/var/run/secrets/kubernetes.io/serviceaccount', '/run/secrets/kubernetes.io/serviceaccount'].exists(p, self == p || self.startsWith(p + '/') || p.startsWith(self + '/'))",message="mountPath must not be at, under or above a reserved mount: ..."
	MountPath string `json:"mountPath"`
	Secret SecretKeyRef `json:"secret"`
}

type SecretKeyRef struct {
	Name string `json:"name"` // DNS-1123 subdomain, MaxLength=253
	Key  string `json:"key"`  // ^\.?[-_a-zA-Z0-9][-._a-zA-Z0-9]*$, MaxLength=253
}
```

- The `mountPath` pattern accepts only absolute, normalized paths (it rejects
  `/` alone and empty, `.` or `..` segments). The CEL rule reserves the
  operator's mounts, the import Job's mount and the service account directory,
  also through `/run` (`/var/run` links to `/run` in the image). The kubelet
  makes the operator's relative `conf/truststores` absolute from `/`, so the
  reserved path is `/conf/truststores`. It is a guard against mistakes, not a
  security control. `MaxItems`/`MaxLength` keep the CEL cost in budget. Files
  the kubelet or runtime manage (`/etc/hosts`, `/etc/resolv.conf`,
  `/etc/hostname`) are not reserved: a mount there replaces them, by design.
- `SecretKeyRef`, not `v1.SecretKeySelector`: `optional` with `subPath`
  makes the kubelet mount an empty directory, and the upstream type accepts
  an empty name or a `..` key that the Pod API later rejects.

`internal/resources/rhbk/statefulset.go` — per entry `i`, `DecorateVolume`
adds Secret volume `secret-mount-<i>` (one item key→key, `defaultMode: 0440`);
`DecorateVolumeMounts` adds `{mountPath, subPath: key, readOnly: true}`.
`subPath` keeps the rest of `/etc` visible. The one item makes a missing key
fail the mount; `subPath` alone would mount an empty directory. `0440` is
group-read: the image runs with GID 0, and on OpenShift the restricted-v2
`fsGroup` owns the file. The realm import Job copies the pod template, so it
gets the same files.

Missing Secret or key: default Kubernetes behavior, by decision (2026-12-05).
The pod waits in `ContainerCreating` (`FailedMount`) and starts when the Secret
appears. With `instances: 1` Keycloak is down until then. A corrected name or
key replaces neither the stuck pod (`OrderedReady`) nor a realm import Job
created in the meantime. Delete the Job first, then the pod: the import
controller ignores Job deletes, and the pod turning Ready makes it create a
new Job. Any change to `secretMounts` rolls the
running pods; a changed Secret reaches a pod only after a restart.

Not changing: RBAC, watches, securityContext, init container, reconciler flow.

## Tests (red first)

envtest, `internal/controller/keycloak_secret_mounts_test.go` (apart from
`keycloak_controller_test.go`, which SEC.3 edits). Mounts are resolved to
*path → Secret, key, mode, read-only*, so tests pin behavior, not names.

1. Renders: no entries → no Secret files (existing CRs gain no mount); keytab +
   `krb5.conf` → both files, `0440`, read-only; the realm import Job gets the
   same files.
2. Rejects every path the operator mounts — paths come from the realm import
   Job, which copies the StatefulSet template and adds its own mount, so a new
   unconditional operator mount cannot slip past the CEL rule. It fails if the
   list has
   `/opt/keycloak/conf/truststores` instead of `/conf/truststores`, or if the
   Job mount moves.
3. Rejects at admission: relative path, empty segment, `..` segment, under /
   above an operator mount, service account directory (also through `/run`),
   duplicate `mountPath`, a path under another entry, empty Secret name,
   invalid key.
4. Accepts paths that only share a prefix with an operator mount or with
   another entry (`/etc/krb5` next to `/etc/krb5.keytab`).

e2e (OpenShift), `test/e2e/e2e_rhbk_instance_test.go`: the instance is applied
**before** the keytab Secret (after deleting any old Secret and pod, so a rerun
starts a new pod); the test waits for `FailedMount` naming the
Secret (events of the current pod only), applies it, waits for the pod to be
Ready (the CR's Ready is not enough, see Out of scope), and the admin login
proves recovery. A new It reads `/etc/krb5.keytab` with `oc exec` (readable
under restricted-v2). The
`[keycloak] rhbk_instance` snapshot gains `secretMounts` (and SEC.1's
`realmImportPolicy`, missing since SEC.1).

## Out of scope

- ConfigMap sources — put `krb5.conf` in a Secret key.
- Restart on Secret change — later, Stakater Reloader with
  `--reload-strategy=annotations` (the builder keeps pod template annotations).
- Status during a failed mount: `IsStatefulSetReady` treats an empty status
  as ready and the StatefulSet watch ignores ready→not-ready, so the CR can say
  Ready while the pod waits for a Secret. A KeycloakImport also reports
  success while its Job waits for a Secret. Both are pre-existing: FIX.2
  (📝 Draft).
- Kerberos realm configuration; `rhbk-instance` chart pass-through; release.

## Done means

Tests 1–4 green (`make test`), `make lint` clean, `make manifests generate`
no diff; e2e green on OpenShift or reported as not run; README, sample and
roadmap FEAT.1 ✅. Upgrade: additive optional field; existing CRs render the
same template.
