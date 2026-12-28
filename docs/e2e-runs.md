# e2e runs

One row for each run of the e2e suite before a release. The release gate reads
this table (`hack/check-release-gate.sh`,
[ADR 0002](adr/0002-e2e-runs-on-openshift-before-a-release.md)).

- **Commit**: the commit on `main` that the suite tested.
- **Result**: `pass` or `fail`.
- **Evidence**: a link to the log of the run.

No run is recorded yet. The gate applies from the first version after v0.0.23.

| Version | Commit | Date | Cluster | Result | Evidence |
|---|---|---|---|---|---|
