# Cross-repository Source Reconciliation — 2026-12-22

This is a compact source-overlap and readiness map. Main branches and exact PR
heads are authoritative; refresh them before integration. It is not a release,
host-acceptance or independent-review record.

## Current heads and candidates

- Server `main`: `3afa20d6990912974ea238c84631ff9496ef8629`.
- Agent `main`: `23658c320f33d19acd055c323b9b533d9aa73e99`.
- CRL consumer pair: Server #196 / Agent #89, exact native pair passed.
- CRL serialization: Server #197, stacked on #196; all 24 exact-head checks passed.
- Agent runtime CA/DACL: #90; exact-head checks must validate the expanded Windows tests.
- Agent heartbeat synchronization: #91; native x100/full/vet evidence exists; fresh exact-head checks required.
- Agent #86 remains blocked by strict DEC-086 license findings.

## Branch overlap and integration decisions

| Scope | Current-main boundary | Disposition |
|---|---|---|
| Server #170 | CRL validation and atomic replacement exist; read/compare/publish serialization was missing. | #197 ports the protected sidecar lock and current-lifecycle regressions only. Do not restore stale HTTPS/receipt behavior. |
| Server #181 / Agent #78 | Current NATS authentication paths use current CRL material. | #196/#89 port the missing/future/invalid-signature/wrong-issuer/revoked consumer negatives into surviving NATS test files. Keep current receipt/restart and unapproved-CA coverage. |
| Server #179 / Agent #76 | Signed NATS rotation/activation is already present. | No parallel activation protocol without a security disposition against current main. |
| Server #185 / Agent #81 | TLS 1.3/hybrid profile and broker identity validation remain. | Review negotiated-state telemetry separately; do not replace current transport or workflow pins with stale branches. |
| Server #187 | Single-node direct WSS bind exists; distributed execution does not. | Remote SQL, multi-NATS/Master, SNI dispatch and HA remain future #171 work. |
| Server #194 / Agent #87 | NATS-only legacy HTTP/config/listener retirement remains a paired open scope. | Preserve shared NATS handlers and migrate tests before deleting HTTP fixtures. Keep #194/#87 behind the documented #22/#53 sequence. |
| Agent #90 | Broker CA file mode/owner/DACL checks are added on opened file handles. | Independent Windows security review and exact-head CI required; reconcile adjacent #87 test/workflow changes before integration. |
| Agent #91 | Heartbeat regression now waits for actual delivery rather than a fixed sleep. | Test-only and independent from runtime. Reconcile #87's `cycle_test.go` change before integration. |

## Agent runtime and heartbeat scope

Agent #90 changes the broker CA trust loader and tests. Unix keeps the existing
group/world-writable rejection. Windows validates the opened handle's owner and
DACL, accepts the current process identity/SYSTEM/Administrators as trusted
writers, and rejects untrusted explicit/inherited write or control ACEs, null or
missing DACLs, unsupported ACE types, and malformed entries. The focused
Windows CI step is added. Native Linux diagnostics passed the runtime logic and
Unix mode tests; the expanded Windows owner/handle regressions in #90 still
require exact-head Windows CI and independent security review.

Agent #91 changes only the heartbeat test: it waits for two delivered device
and running-claim heartbeats, bounds the wait, verifies sequence/pending/claim
identity and no HTTP fallback, then joins the worker before inspecting state.
Native Linux heartbeat x100, full suite and vet have passed on the diagnostic
source. Fresh #91 exact-head checks and #87 semantic reconciliation remain.

Both patches apply cleanly to the #87 head, but application success is not
semantic integration approval. Keep the PRs separate and do not import scanner
#86 history or change product runtime in the heartbeat patch.

## CRL and license-policy boundaries

Server #196 / Agent #89 preserve current-main NATS CRL-consumer negatives.
Server #197 serializes the protected CRL read/compare/publish operation and
tests rejection of a revoked Master on a new NATS session. None defines a
maximum CRL age or established-session revocation policy; both remain owner
decisions under #107.

Agent #86's strict DEC-086 scan remains failed with ten MPL-2.0 and one
BSD-2-Clause-Views scanner-tool finding. The alternative-scanner diagnostics
have not established complete accepted coverage. No ignore, allowance,
dependency change or policy weakening is approved.

## Qualification gates

Gate 0 is OPEN and Gate 1 is BLOCKED. The small-fleet profile is one Server
with Master, local SQLite and mandatory co-located NATS. Agents use outbound
NATS WSS/TLS and do not use SSH or HTTPS fallback. Owner workstation W1/W2,
full Debian 13/systemd with SELinux Enforcing (#22), then separate-host Agent
qualification (#53) remain outstanding. CI and diagnostic candidates are not
host, release or production acceptance.
