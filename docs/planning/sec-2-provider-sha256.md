# SEC.2 — provider JAR checksum verification

Story: `docs/roadmap.md` SEC.2 (👍 Approved 2026-11-28). Driver: issue #5
(provider JARs downloaded at pod start with no integrity verification).

## Why (one paragraph)

With `spec.providers`, an init container curls each JAR straight onto the
IdP's classpath on every pod start. Whoever controls the URL, the server, or
the path between them executes arbitrary code inside Keycloak — every realm,
token and credential. The same tag can serve different bytes tomorrow, so
restarts silently change deployed code. Two latent bugs make it worse: the
script interpolates `$(ENV_NAME)` — bash *command substitution*, so the URL
env var was never expanded correctly — and curl runs without `--fail`, so an
HTTP error page can be saved as a "JAR" without complaint.

## Governing constraints

- CLAUDE.md invariant 1 (secrets by reference) — the URL may come from a
  Secret; it must stay an env-var reference, never be inlined into the script.
  The checksum is not a secret and is a plain CRD field.
- Invariant 4 (honest status/fail closed) — any download or verification
  failure must fail the init container, never fall through to pod start.
- Invariant 5 — pre-built optimized images (`spec.image`, issue #5's longer
  term option) are a separate story; not smuggled in here.

## Design

- `api/v1alpha1/keycloak_types.go`: `Provider` gains
  `SHA256 string \`json:"sha256"\`` — **required**,
  `+kubebuilder:validation:Pattern=^[a-fA-F0-9]{64}$`. Breaking change for
  existing CRs: migration = add the field (release note in PR).
  **Changed in review:** the schema keeps the field optional for one release
  and the operator requires it, because OLM refuses an upgrade when an existing
  CR misses a required field, while the old CRD drops the field. See
  `docs/upgrade-notes.md`.
- `internal/resources/realm/providers_import_init_container.go`: rewrite the
  one-liner into a fail-closed script:
  - `set -euo pipefail`
  - `PROVIDERS_DIR="${PROVIDERS_DIR:-/opt/keycloak/providers}"` (overridable
    only so tests can execute the script against a temp dir)
  - per provider: `curl -Lf --show-error --cacert … -o "$PROVIDERS_DIR/<name>"
    "${ENV_NAME}"` then `echo "<sha>  <path>" | sha256sum -c -`
  - digests lowercased in Go before templating.
- `make manifests generate` regenerates CRD YAML; sample + e2e fixtures +
  envtest controller fixtures gain `sha256`.
- NOT changing: provider volume/mounts, SecretOption shape for `url`, the
  RHBK container, RBAC.

## Tests (red first)

- `internal/resources/realm/providers_import_init_container_test.go` (new):
  - table-driven: script contains `set -euo pipefail`, per-provider curl with
    `--fail` and quoted `"${ENV}"`, and a `sha256sum -c` guard per provider;
    env wiring for value vs secret URLs.
  - executable coverage of the mismatch path: run the generated script under
    bash with a stubbed `curl` on PATH and `PROVIDERS_DIR` pointing at a temp
    dir — correct checksum → exit 0, file present; wrong checksum → non-zero
    exit (fails closed). Skipped when `sha256sum`/`bash` is unavailable
    (macOS dev boxes); runs on Linux CI.
- `internal/controller` envtest: creating a `Keycloak` whose provider lacks
  `sha256` is rejected by the CRD schema (red: accepted today).

## Out of scope

`spec.image` / pre-built optimized images (follow-up story if wanted);
digest pinning of the RHBK image itself (#9, SEC.6); verifying real provider
downloads on a live cluster (#21 e2e lane).

## Done means

`spec.providers[].sha256` required with pattern; init container verifies and
fails closed; mismatch covered by an executed test; `make test` + `make lint`
green; manifests/deepcopy regenerated; sample/fixtures updated; roadmap SEC.2
✅ with this plan linked; closes #5 with a release note on the required field.
