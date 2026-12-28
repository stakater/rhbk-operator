# DX.1 — `make verify` umbrella + post-edit hook

Story: `docs/roadmap.md` DX.1 (👍 Approved 2026-11-28). Driver: issue #17
(DoD run manually; process gaps like this are how unverified changes ship).

## Why (one paragraph)

The DoD is `make test` + `make lint` + no-diff generated artifacts, run by
hand and therefore skippable. kube-ward's answer — one umbrella target, run
by CI and by a Claude Code post-edit hook — is the house pattern (ADR-0012
there); this story ports it.

## Governing constraints

- Honesty invariant: the gate must actually fail on stale codegen, not just
  re-generate and shrug — hence `hack/verify-no-diff.sh`.
- Invariant 5: the shared `stakater/.github` workflow is not modified; the
  verify job is additive in this repo's own workflow.

## Design

- `Makefile`: `verify` runs `fmt manifests generate` through
  `hack/verify-no-diff.sh`, then `vet build lint test`. The script compares the
  tree before and after the run, so it also finds a new generated file that is
  not committed, and it works on uncommitted edits.
- `.github/workflows/pull_request.yaml`: new `verify` job (checkout,
  setup-go from go.mod, `make verify`) beside the shared operator workflow.
- `hack/verify-hook.sh` + committed `.claude/settings.json`: PostToolUse on
  Write|Edit runs `make verify` after Go/go.mod/go.sum edits; no-ops on docs.
  Worktree-aware (verifies the tree the edited file lives in).
- CLAUDE.md + method.md updated: the "no verify gate yet" caveats are gone.

## Tests (red first)

Build tooling, verified by execution rather than unit tests — output seen:
- hook pipe-test: docs edit → no-op; Go edit → full `make verify` green;
- stale CRD, stale deepcopy, unformatted Go, new untracked file → the no-diff
  step fails and names the file; clean or regenerated tree → passes.

## Out of scope

Wiring `make verify` into the shared `stakater/.github` workflow (their
repo); e2e in the gate (#21); yamllint (lint help-text mentions it but the
target never ran it — unchanged here).

## Done means

Target exists and is green; CI runs it on PRs; hook wired in `hack/` +
`.claude/settings.json`; CLAUDE.md/method.md updated; roadmap DX.1 ✅;
closes #17.
