# SEC.9 — production logging/endpoint hygiene

Story: `docs/roadmap.md` SEC.9 (👍 Approved 2026-11-28). Driver: issue #13
(`--verbose` everywhere, development logger, insecure metrics default).

## Why (one paragraph)

The RHBK container always starts with `--verbose` and the import job runs
`kc.sh --verbose build/import` — debug-level IdP logs in production can
include request details that don't belong in a log aggregator, and the job
logs sit next to realm content. The operator itself uses zap's development
config (stack traces on warn, no sampling), and the in-code metrics default
binds plaintext `:8080` on all interfaces — the shipped kustomize overlay
fronts it with kube-rbac-proxy on 8443, but anyone running the binary with
defaults gets an open endpoint.

**Corrected in review:** `--verbose` is not debug logging. Keycloak prints full
error details (stack traces) when a `kc.sh` command fails; the log level stays
the same (`KC_LOG_LEVEL`). The change is still right: stack traces are opt-in.

## Governing constraints

- Invariant 1 (secrets by reference) — quieter logs reduce the chance a
  provider URL from a Secret or realm detail lands in output; no log line
  may print secret values regardless.
- Invariant 5 — no behavior change beyond log level and defaults; the
  kustomize overlay keeps its explicit flags.

## Design

- `api/v1alpha1/keycloak_types.go`: `Verbose bool` (`+optional`) on
  `KeycloakSpec` — opt-in `--verbose` for the instance.
- `internal/resources/rhbk/statefulset.go`: `--verbose` only when
  `spec.verbose`.
- `internal/resources/realm/realm_import_job.go`: `Build` gains a `verbose
  bool` (from the target Keycloak's spec, which the import controller
  already fetches); `kc.sh` runs without `--verbose` unless set.
- `cmd/main.go`: `zap.Options{Development: false}` (level/encoder still
  overridable via the bound `--zap-*` flags); metrics default
  `--metrics-bind-address=0` (disabled unless asked) — the overlay already
  passes `127.0.0.1:8080` behind kube-rbac-proxy, so deployments are
  unchanged.
- `make manifests` regenerates the CRD (new optional field — no migration).

## Tests (red first)

- `statefulset_test.go`: default args have no `--verbose`; `spec.verbose:
  true` adds it (red: always present today).
- `realm_import_job_test.go`: job command has no `--verbose` by default;
  verbose=true includes it (red: hardcoded today).
- `cmd/main.go` defaults: not unit-tested (flag plumbing); verified by
  inspection and the overlay's explicit flags — stated honestly.

## Out of scope

Operator log redaction audit (no finding of leaked secrets today);
NetworkPolicy for the operator's own namespace; changing the kube-rbac-proxy
overlay.

## Done means

Verbose opt-in on instance + import job; zap production config; metrics
disabled by default in-code (secured via overlay in deployments);
`make test` + `make lint` green; CRD regenerated; roadmap SEC.9 ✅; closes #13.
