# FIX.2 — honest Keycloak and KeycloakImport readiness

Story: `docs/roadmap.md` FIX.2 (👍 Approved 2026-12-05 by the team admin who
asked for it). Driver: the FEAT.1 smoke test on kind. A new instance whose
Secret did not exist yet reported `ReconcileSuccess=True` while its only pod
waited in `ContainerCreating`. A KeycloakImport reported True while its import
Job still ran. Stacked on `feat/secret-mounts` (PR #50), because the Done line
removes a FEAT.1 e2e workaround.

## Why (one paragraph)

GitOps health checks, the KeycloakImport controller and people read
`status.conditions[ReconcileSuccess]`, and three code paths make it lie.
`IsStatefulSetReady` compares `status.readyReplicas` with `status.replicas`:
a new StatefulSet has an empty status (0 == 0), so the CR goes True at once,
and after a spec change the status is stale, so the CR stays True. The
StatefulSet watch passes only not-ready→ready updates, so the CR never sees
the drop to not-ready. The import controller reports success as soon as a Job
exists, even a running or failed one; the Job watch ignores failed and deleted
Jobs; and a Job built from a broken pod template (for example a wrong Secret
name) is never rebuilt after the fix. So FEAT.1 had to document "delete the
Job first, then the pod".

## Governing constraints

- Invariant 4 (honest status): Ready only on observed state. This is the
  story.
- Invariant 3 (idempotent reconcilers): no new resource kinds. A rebuild
  deletes the old Job (foreground); the reconcile after the delete event
  creates the new Job through the existing create path, with the same name
  and owner labels. A Job pod template is immutable, so the Job is created,
  not updated, and only after the old Job is gone. A second reconcile on a
  cache without the new Job can still get AlreadyExists, which the error
  backoff retries; that blind Create and the AlreadyExists after an import
  Secret change are FIX.3.
- Invariant 1 (secrets by reference): the new status messages are fixed text
  plus the Job name or the API error. They contain no Job logs and no Secret
  data.
- Invariant 2 (tenant isolation): the Job lookup now selects by owner name
  and namespace (`realm.GetImportJobs`, as the cleanup already did), so an
  import never deletes the Job of a same-name import from another namespace;
  with the new delete watch, that pre-existing deletion would repeat at
  once. Same-name imports still share the import Secret name and still
  overwrite it in turn (the Secret watch matches on the owner name), and the
  first import then replaces its own Job; FIX.3 holds that.
- Invariant 5 (scope): the post-import rollout, the finalizer flow and the
  Job name stay as they are.

## Design

- `internal/resources/utils.go` — `IsStatefulSetReady` mirrors
  `oc rollout status` for our partitioned RollingUpdate:
  `observedGeneration >= generation`, `readyReplicas >= desired` and
  `updatedReplicas >= desired`. `desired` is `spec.replicas` (1 when nil, the
  API default). New `IsJobFailed` and `IsJobFinished`, next to
  `IsJobCompleted`.
- `internal/controller/keycloak_controller.go` — the StatefulSet update
  predicate becomes `statefulSetReadinessChanged`: ready(old) != ready(new).
  The reconcile body does not change.
- `internal/resources/realm/realm_import_job.go` — `Build` puts the
  annotation `realm.stakater.com/pod-template-hash` on the Job: an FNV hash
  of the StatefulSet's `spec.template.spec` (JSON). Template metadata is left
  out, because the post-import rollout and `oc rollout restart` change only
  annotations. `NeedsRebuild(job, sts)` is true when the hash differs and no
  import pod has started: `status.ready`, `status.succeeded` and
  `status.failed` are 0 and `status.uncountedTerminatedPods` is empty (the
  Job controller lists an ended pod there before it counts it). Where the
  cluster does not report `ready`, an active pod counts as started.
  `Active` also counts a pod stuck in `ContainerCreating`; the import
  container has no probes, so a ready pod runs the import, and it finishes
  with the spec it has. A Job without the annotation (built by an older
  operator) is kept, so the upgrade does not touch it.
- `internal/controller/keycloakimport_controller.go`:
  - After the Keycloak Ready check, the StatefulSet itself must be ready
    (`IsStatefulSetReady`), else False, "RHBK instance not ready", and a
    requeue after 15s. The Keycloak status lags behind the StatefulSet by one
    reconcile; this check closes that window. The Keycloak status change
    that follows normally wakes the import; the requeue covers a missed
    event.
  - Not complete (a new Job included), `handleUnfinishedJob`:
    - being deleted: False, "Waiting for the import job to be deleted";
    - failed: False, "Import job `<namespace>/<name>` failed: delete it, or
      change the realm JSON or a substitution, to run it again". Only a
      person reruns a failed import; a pod spec change does not;
    - `NeedsRebuild`: delete it (foreground), False, "Import job is
      outdated: rebuilding it from the new pod template". A failed delete is
      returned, so controller-runtime retries it;
    - otherwise: False, "Waiting for the import job to complete".
  - Complete, and the post-import rollout not done: annotate the pod
    template, False, "Waiting for the RHBK instance to restart after the
    import". Then "RHBK instance not ready" until the restart ends, then
    True. The status never shows True before the restart.
  - Job watch, import Jobs only (owner label; the cache holds every Job):
    `jobFinishedChanged` passes an update when the Job turns complete or
    failed. `unfinishedJobDeleted` passes the deletion of a Job
    that did not complete: a finished foreground delete or a person's delete
    then gets a new Job. The delete of a completed Job does not start a new
    import by itself; the next reconcile for another reason does, as before.
- `api/v1alpha1/keycloak_types.go` — the FEAT.1 field description loses the
  "delete the Job first" sentence. After a fix, the stuck pod must be
  deleted (StatefulSet `OrderedReady`), and an import Job only when one of
  its pods already ended. `make manifests` regenerates the CRD
  description only. There is no schema change.
- `test/e2e/e2e_rhbk_instance_test.go` — remove the `oc wait pod` workaround.
  While the pod waits for its keytab, assert that the CR is not Ready. Both
  e2e files wait up to 10m for the Keycloak and the KeycloakImport, because
  Ready now waits for the pods and the Job.
- `internal/controller/suite_test.go` and `test/crds/` — a test-only
  ServiceMonitor CRD stub, so the envtest Keycloak reconcile reaches the
  status code.
- No RBAC change: the operator already watches, lists and deletes Jobs.

## Tests (red first)

1. `internal/resources/utils_test.go` — table for `IsStatefulSetReady`: nil;
   new (empty status); all ready; generation ahead; pod stuck (ready 0);
   rollout half done (updated < desired); scale-up pending; replicas unset.
   The rows are real StatefulSet states, `status.replicas` included. Red on
   "new", "generation ahead", "rollout half done", "scale-up pending" and
   "replicas unset means one, so no pod is not ready".
2. `internal/resources/realm/realm_import_job_test.go` (new) — table for
   `NeedsRebuild`: a pod that waits for a Secret after a spec change (true);
   no pod yet (true); spec unchanged, or only template annotations changed
   (false); a pod that runs the import or succeeded (false); no hash (false);
   failed, or pods failed before the Failed condition (false); an active pod
   with no ready count (false); a pod that ended but is not counted yet
   (false).
3. `internal/controller/readiness_test.go` (new) — tables for
   `statefulSetReadinessChanged` (red: ready→not-ready), `jobFinishedChanged`
   (red: running→failed) and `unfinishedJobDeleted` (red: running and failed
   deleted); both Job predicates ignore Jobs without the owner label (red). A
   failed delete of an outdated Job is returned (red, fake client).
4. Same file, envtest Keycloak: False right after creation, before the
   StatefulSet has a status (red); False while the pod waits; True with the
   pod ready; False again after a spec change (red).
5. Same file, envtest import: a running Job is False (red); a failed Job is
   False with its name (red) and is kept after a pod spec change. A Job whose
   pod waits for a Secret is kept after a template annotation change and
   rebuilt after a pod spec change (red). A completed Job is kept; a
   reconcile before the restart ends stays False and requeues (red), and the
   import goes True after it. A same-name import from another namespace does
   not delete the Job (red).
6. `keycloakimport_controller_test.go` "should sync import job" checks the
   messages in order. `FakeStatefulSetStatus` and `SetJobCondition` are
   shared.

Smoke (kind, operator from this branch): new instance before its Secret;
Secret created; a typo on a running instance; a rollout; import Job running;
import Job stuck on a missing Secret, then rebuilt after the CR fix; a failed
import; a Job deleted by hand; operator restart; a Job created by the old
operator (no hash) after the upgrade.

## Out of scope

- Accepted: a Job with a failed pod is never rebuilt automatically, even
  when its retry pod waits on the old spec. A waiting pod that is evicted or
  deleted also counts as failed. A person deletes it; its status
  says it waits.
- Accepted: `status.ready` reaches the operator 1 to 3 seconds after the
  import pod is ready (kubelet, Job controller batch, cache). A rebuild in
  that window kills the pod during `kc.sh build`, which runs before the
  import, so no realm is half imported; the new Job runs the import.
- Accepted consequence: Ready means every desired pod is ready. When one pod
  of a multi-replica instance restarts (for example after a failed liveness
  probe), the Keycloak CR and its imports show not ready until it is back.
- Accepted consequence, new with this story: the post-import rollout makes
  the Keycloak CR False while the pods restart. A multi-replica instance is
  False for the whole rolling restart, and every KeycloakImport of the
  instance shows "RHBK instance not ready" until it ends. This is the honest
  state; before FIX.2 the status hid it.
- Accepted: an import that completes while the instance restarts adds its
  annotation after the restart ends, so N imports that complete together
  restart the instance N times in turn. Before FIX.2 the restarts merged
  only when the annotations landed before the StatefulSet controller created
  the replacement pod (about 2 seconds in the smoke test; `OrderedReady`
  waits for a starting pod).
- Accepted: a Kubernetes upgrade that adds a defaulted PodSpec field changes
  the hash, so an unfinished import Job can be rebuilt once. A completed Job
  is never touched.
- Accepted (kubectl semantics): after a scale-down during a rollout, the CR
  can go True while pods of the old revision terminate, as
  `oc rollout status` does.
- FIX.3 (Draft): same-name imports in different namespaces share the Job
  and import Secret names, so the second one overwrites the first one's
  import Secret and cannot create its Job; the deletion branch does not
  return after it removes the finalizer; the AlreadyExists retry when a Job
  is replaced (until then the import still shows True for the old content);
  `HandleError` returns the status write result, not the error, so a
  transient API error (for example on the old-revision Job delete or the
  Job list) is not retried until another event; a running import Job is
  deleted when the import content changes. All pre-existing.
- SEC.8 (Draft): `spec.instances: 0` reports Ready with no pod, as before.
- Separate `Available`/`Progressing` conditions: a new status API needs its
  own story.

## Done means

Roadmap Done line; the red tests above fail before the fix and pass after;
`make test` and `make lint` (`GOTOOLCHAIN=go1.24.0`) green;
`make manifests generate` has no diff; FEAT.1 field description, FEAT.1 plan
and roadmap updated. Upgrade: an unfinished Job created by an older operator
has no hash annotation, so it is kept; a person deletes it to rebuild it. A
completed Job is not touched. An import whose Job failed under an older
operator could show True; after the upgrade it shows False with the failed
message, so a health check that reads the condition no longer reports it
healthy. The Done phrase "the Job is
rebuilt when the pod template changes" means: a Job whose pod has not
started is rebuilt when the pod spec changes; template annotations do not
count.
