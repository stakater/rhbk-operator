# REL.1 — validate the OLM upgrade path before a release

Story: `docs/roadmap.md` REL.1. Driver: issue #28.

## Why (one paragraph)

A release is a hand edit of `catalog/channels.yaml`, and nothing checks it. A
`skipRange` that stops too early leaves installations without an update. A
version that is not the next one is worse to notice: the push workflow computes
its own next version, does not find it in the channel, and publishes nothing.
`generate-catalog-index.sh` also continues after a failed `opm render`.

## Governing constraints

- Invariant 4 (honest status): a failed render must stop the build.
- The shared workflow in `stakater/.github` computes the version and calls
  `make catalog-render`. This change does not modify it.

## Design

- `hack/catalogcheck`: reads `package.yaml`, `channels.yaml` and the git tags.
  It requires one channel head, a head that is the latest release or the next
  version after it, and an upgrade path from every released version through
  `skipRange`, `replaces` or `skips`. Version ranges use `blang/semver`, the
  library that OLM uses.
- `make catalog-validate` runs it. A CI job runs the target on pull requests.
- `generate-catalog-index.sh`: stops on the first error and runs
  `opm validate` on the rendered index.
- `DEPLOY.md` describes the current release flow. It described
  `catalog/index.yaml`, which no longer exists.

The issue asks for a `replaces` chain to the previous release. The catalog has
one entry with a `skipRange` instead, so the check accepts both forms.

## Tests (red first)

`hack/catalogcheck/main_test.go`: valid `skipRange` and `replaces` channels, a
stale `skipRange`, a typo in `replaces`, a version that is never published, two
heads, a duplicate, a loop, and missing git tags.

## Out of scope

The install and upgrade test on a cluster (item 3 of #28). It needs OpenShift
with OLM. The story stays in progress until it exists.

## Done means

`make test`, `make lint` and `make catalog-validate` green, and the real
catalog rendered and valid. #28 stays open for item 3.
