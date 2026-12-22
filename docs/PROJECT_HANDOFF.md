# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-22. Read [AGENTS.md](../AGENTS.md) and the
[Implementation Backlog](IMPLEMENTATION_BACKLOG.md) before continuing. Live
GitHub branches, PRs, issues and exact-head checks are authoritative.

## Authoritative source and gates

- Server `main`: `3afa20d6990912974ea238c84631ff9496ef8629`.
- Agent `main`: `23658c320f33d19acd055c323b9b533d9aa73e99`.
- Server docs PR [#195](https://github.com/gitarman94/Euryphos/pull/195) is draft/open
  and carries the current handoff, backlog and cross-repository reconciliation.
- Gate 0 remains **OPEN**; Gate 1 remains **BLOCKED**. CI and diagnostic branches
  do not establish host qualification, release approval or production readiness.

## Single next action

Obtain independent review of the current source candidates in dependency order:
Server [#196](https://github.com/gitarman94/Euryphos/pull/196) paired with Agent
[#89](https://github.com/gitarman94/Euryphos-Agent/pull/89), then stacked Server
[#197](https://github.com/gitarman94/Euryphos/pull/197), followed by the separate
Agent [#90](https://github.com/gitarman94/Euryphos-Agent/pull/90) runtime and
[#91](https://github.com/gitarman94/Euryphos-Agent/pull/91) heartbeat reviews.
Do not merge without the required independent reviews and explicit integration
authorization.

## Current source candidates

- **CRL consumers:** Server #196
  `b75e6b7413416cd3cdb7975ab573b32c35330bf3` / Agent #89
  `36be92b7a42921eb3aa1e2a230e53aaaf18a06af`. Exact native pair and normal
  PR/push checks passed. Current NATS negative tests are preserved without
  restoring retired HTTP fixture dependencies.
- **CRL serialization:** Server #197
  `3997625ae059817fc6aa6c8944d90c77be50994a`, stacked on #196 and paired with
  unchanged Agent #89. All 24 exact-head checks passed, including protected
  sidecar-lock concurrency/symlink tests and pinned-NATS revoked-Master new-session
  coverage. Independent review remains outstanding.
- **Agent broker-CA permission hardening:** Agent #90
  `eebe63c4cf4b148136888aaf69b114a12226a507`. Unix now requires the CA bundle
  owner to be root or the effective Agent UID, fails closed when owner metadata
  is unavailable, and retains group/world-writable rejection. Windows validates
  the opened handle's owner/DACL, including explicit/inherited ACE negatives,
  SYSTEM/Administrators owner positives, missing-reader rejection, state-key
  no-mutation and opposite-trust duplicated-handle tests. Exact-head validation
  passed 6/6, including Go tests, pinned-NATS, vet, Linux/Windows/macOS builds,
  package assembly, Windows DACL tests, process-tree and supply-chain:
  [PR run 51134242063](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51134242063).
  Independent security review and #87 semantic overlap review remain required.
- **Heartbeat test synchronization:** Agent #91
  `2ca9699a8e3e366b83e9edf4344bf9473f26029b`. Test-only change waits for two
  delivered NATS heartbeats with a bounded timeout and joins the worker before
  checking state. Native Linux x100/full-suite/vet evidence and all 6/6 exact-head
  checks passed, including pinned-NATS, vet, builds/package, process-tree and
  supply-chain: [run 51132825992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132825992).
  Test-maintainer review and #87 semantic overlap review remain required.

## Scanner and policy boundary

Agent [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains
draft/open and fails the strict DEC-086 supply-chain gate. The findings include
ten MPL-2.0 and one BSD-2-Clause-Views scanner-tool dependency. Diagnostic
alternative-scanner work has not produced a complete accepted module inventory.
Do not add ignores/allowances, alter dependencies, or weaken license policy
without an explicit owner-approved disposition.

No CRL maximum-age or established-session termination policy was introduced.
Those remain owner/security decisions under [#107](https://github.com/gitarman94/Euryphos/issues/107).

## External dependencies and architecture guardrails

Owner workstation trust/restart evidence remains outstanding. Complete workstation
W1/W2, then full Debian 13/systemd Server qualification with SELinux Enforcing
under [#22](https://github.com/gitarman94/Euryphos/issues/22), then separate-host
Agent qualification under [#53](https://github.com/gitarman94/Euryphos/issues/53).
Do not advance #53 before #22.

The supported small-fleet profile remains one Server with Master, local SQLite
and mandatory co-located NATS. Agents connect outbound via NATS WSS/TLS on the
selected IPv4 TCP 443 endpoint; native NATS remains loopback-only and Master
HTTPS uses a non-colliding address/port. Agents do not use SSH or HTTPS fallback.
Preserve TLS 1.3 hybrid-PQC enforcement without classical fallback. The installer
operator runbook remains DRAFT; no approval or owner-host acceptance is implied.
