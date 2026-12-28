#!/usr/bin/env bash
# Fails when catalog/channels.yaml releases a new version without a green e2e
# run in docs/e2e-runs.md for the same code (ADR 0002).
#
# Usage: hack/check-release-gate.sh <base-ref>
set -euo pipefail

channels=catalog/channels.yaml
runs=docs/e2e-runs.md

head_version() {
  sed -n 's/^ *- name: *rhbk-operator\.\(v[0-9][0-9.]*\) *$/\1/p' | sort -V | tail -1
}

fail() {
  echo "✗ release gate: $*" >&2
  exit 1
}

base=$(git rev-parse --verify --quiet "${1:?usage: $0 <base-ref>}^{commit}") || fail "unknown base ref $1"
released=$(git show "$base:$channels" | head_version)
version=$(git show "HEAD:$channels" | head_version)
[ -n "$version" ] || fail "no version found in $channels"

if [ "$version" = "$released" ]; then
  echo "✓ release gate: no new version ($version)"
  exit 0
fi

# Columns: | version | commit | date | cluster | result | evidence |
commit=$(git show "HEAD:$runs" | awk -F'|' -v v="$version" '
  { for (i = 1; i <= NF; i++) gsub(/^[ `]+|[ `]+$/, "", $i) }
  $2 == v && $6 == "pass" { c = $3 } END { print c }')
[ -n "$commit" ] || fail "$version has no row with result 'pass' in $runs"

git merge-base --is-ancestor "$commit" HEAD 2>/dev/null ||
  fail "$version was tested on $commit, which is not part of this history"

changed=$(git diff --name-only "$commit" HEAD -- . \
  ':(exclude)docs' ':(exclude)catalog' ':(exclude).github' ':(exclude,glob)**/*.md')
[ -z "$changed" ] || fail "$version was tested on $commit, but these files changed since then:
$changed"

echo "✓ release gate: $version has a green e2e run on $commit"
