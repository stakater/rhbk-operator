# ADR 0001 — JGroups isolation: NetworkPolicy now, cache mTLS deferred

Date: 2026-11-28 · Status: **Accepted** · Story: SEC.4 (issue #7)

## Context

RHBK pods cluster their embedded Infinispan cache over JGroups (TCP 7800,
DNS_PING discovery). Until SEC.4, that port was reachable from any pod in the
cluster; the cache carries sessions, codes, and auth state, so joining or
disturbing it is a tenant-takeover surface. Two candidate controls:

1. **NetworkPolicy**: restrict 7800 to the instance's own pods.
2. **Cache mTLS**: JGroups-level TLS with mutual auth between members.

## Decision

Ship **NetworkPolicy isolation now** (SEC.4); **defer cache mTLS**.

## Rationale

- NetworkPolicy is declarative, zero-config for teams, version-independent,
  and enforced by OVN-Kubernetes on every supported OpenShift. It closes the
  reported attack path (arbitrary pod → cache port) at the network layer.
- JGroups mTLS in RHBK is keystore-based: it needs per-instance cert
  issuance, keystore packaging, rotation, and `cache-config` XML or
  `KC_CACHE_EMBEDDED_MTLS_*` support that varies by RHBK version — all of
  which the operator would have to own. That cost buys defense against an
  attacker who is *already inside the namespace network boundary* (or a
  compromised CNI), a materially smaller threat than the open-port one.
- The two compose: adding mTLS later strengthens, not replaces, the policy.

## Consequences

- Isolation quality now depends on the CNI enforcing NetworkPolicy (true on
  OpenShift OVN-K; clusters with a non-enforcing CNI get no protection —
  documented limitation).
- Cache traffic stays cleartext inside the namespace boundary. Acceptable
  for now; revisit when RHBK's embedded mTLS options stabilize enough to
  automate — that change supersedes this ADR rather than editing it.
