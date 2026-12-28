# TEN.1 — e2e: one team upgrades, the other notices nothing

Story: `docs/roadmap.md` TEN.1 (the e2e clause of its Done line). Driver:
issues #23 and #24. The tenancy document of #14 is a separate change (PR #49).

## Why (one paragraph)

The promise to a team is: bump `spec.version`, your instance rolls, your data
stays, and nobody else is touched. No test does an upgrade, and every test has
only one `Keycloak`. One scenario with two teams proves both parts, and two
separate suites would deploy the same instances twice.

## Governing constraints

- Invariant 2 (tenant isolation): team A must not be able to change team B.
- The import Job copies the realm again only when its content changes, but a
  test that finds an imported realm after the upgrade still cannot tell the
  database from the import. The test needs data that no import contains.

## Design

`test/e2e/e2e_team_upgrade_test.go`, with team A on 26.0-6 (two replicas) and
team B on 26.2-21 (one replica). Each team has its own namespace and database.
Both import a realm with the same name and a different display name.

1. Both instances and imports become ready.
2. An import from team A into the instance of team B is denied, and team B does
   not get the realm.
3. Team A creates a user, then bumps `spec.version`. The rollout completes, the
   admin login works, and the realm and the user are still there.
4. Team B stays ready during the whole rollout. Its pods have the same UID,
   start time and restart count, and its realm is unchanged.

The report has the rollout time and how long both versions ran together. That
is input for the update strategy question in #9.

`E2E_RHBK_VERSION` and `E2E_RHBK_UPGRADE_VERSION` select other versions.

`test/utils/keycloak.go`: the client now uses the TLS setting that it already
prepared and then dropped, so a router with a self-signed certificate works.
The debug log is off, because it would print the admin password.

## Tests

This change is a test. It needs OpenShift, two RHBK images from
`registry.redhat.io`, and about 7 GiB of free memory on the cluster.

## Out of scope

- A managed update strategy for mixed versions (#9).
- An upgrade of the operator itself (#28).

## Done means

The suite is green on OpenShift, and the run is linked in #23 and #24.
