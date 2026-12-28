# SEC.6 — pin the RHBK image by digest

Story: `docs/roadmap.md` SEC.6 (👍 Approved 2026-11-28). Driver: issue #9
(mutable tag + `imagePullPolicy: Always`: deployments can silently change
without a CR change).

## Why (one paragraph)

The image is `registry.redhat.io/rhbk/keycloak-rhel9:<spec.version>` with
`PullAlways`. Red Hat re-tags; any restart or node drain may pull different
bytes than the replicas already running — an effective upgrade (or a
mixed-version cluster against one DB) with no CR change, violating the core
tenancy promise that upgrades are explicit. Digest pinning makes the bytes
part of the spec.

## Governing constraints

- Invariant 5 — no new `spec.image` field: `spec.version` learns the digest
  form instead (one knob, no precedence rules). If a real need for a custom
  repo appears, that's its own story.
- CLAUDE.md "OpenShift awareness in the builders" — the reference logic
  lives in the rhbk builder package, unit-testable.
- SEC.8 owns schema validation of the version string shape.

## Design

- `internal/resources/rhbk/statefulset.go`: new
  `ImageReference(version string) (string, corev1.PullPolicy)`:
  - `26.0-6` → `repo:26.0-6`, `PullAlways` (unchanged for mutable tags —
    revisited and kept: with a mutable tag, `Always` at least makes the
    drift visible/consistent on restart; the *fix* for drift is the digest
    form, documented as the production recommendation).
  - `26.0-6@sha256:<64hex>` → `repo:26.0-6@sha256:…` (valid OCI reference;
    digest wins, tag stays for humans), `PullIfNotPresent`.
  - `sha256:<64hex>` → `repo@sha256:…`, `PullIfNotPresent`.
- `Build()` uses it for `Image` + `ImagePullPolicy`.
- Docs: README `version` row + sample comment show the digest form as the
  production recommendation.

## Tests (red first)

- `internal/resources/rhbk/statefulset_test.go`: table over the three forms
  (and a digest-with-tag round trip) asserting image string + pull policy —
  red today (digest forms produce a malformed `repo:tag@…` tag reference
  with `PullAlways`).

## Out of scope

`spec.image` custom repos; schema validation of `version` (SEC.8); default
digest for the built-in `26.0-6` (would pin all users to bytes we chose —
teams opt in per CR); live upgrade e2e (#23).

## Done means

Digest form supported in `spec.version`; `PullAlways` revisited (kept for
tags, `IfNotPresent` for digests) and documented; README/sample updated;
`make test` + `make lint` green; roadmap SEC.6 ✅; closes #9.
