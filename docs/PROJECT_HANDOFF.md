# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-22. Read [AGENTS.md](../AGENTS.md) and the
[Implementation Backlog](IMPLEMENTATION_BACKLOG.md) before continuing. Live
GitHub branches, PRs, issues and exact-head checks are authoritative.

## Authoritative source and gates

- Server `main`: `3afa20d6990912974ea238c84631ff9496ef8629`.
- Agent `main`: `23658c320f33d19acd055c323b9b533d9aa73e99`.
- Server docs PR [#195](https://github.com/gitarman94/Euryphos/pull/195) is
  draft/open. It now carries the ZIP validation task at the top of the backlog,
  the sanitized transfer continuation, W2 review draft and transfer reconciliation.
- Agent [#93](https://github.com/gitarman94/Euryphos-Agent/pull/93) preserves
  scanner diagnostic code, stacked on Agent #86.
- Agent [#94](https://github.com/gitarman94/Euryphos-Agent/pull/94) preserves
  the original separate runtime/heartbeat patches and transfer validation audit.
- Gate 0 remains **OPEN**; Gate 1 remains **BLOCKED**. CI and diagnostic branches
  do not establish host qualification, release approval or production readiness.

## Single next action — validate preserved ZIP changes before integration

Follow Task 0 at the top of [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md).
Do not merge or overlay the archived patches before exact-base comparison,
native Linux validation, exact-pair packaged NATS validation and independent review.

- **Agent #93 scanner diagnostics:** Current head
  `449d6732a123e473d2bfecdd5f600592b3a81a6c`. Earlier exact-head run
  [#51158820478](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51158820478)
  failed only the supply-chain job: dependency-module upstream tests were
  inadvertently included under readonly module mode and requested go.mod
  updates. The diagnostic artifact [17590441947](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51158820478)
  retained per-target logs. The current candidate separates Agent project tests
  from upstream dependency-module scans; exact-head PR/push runs
  [#51160705471](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51160705471)
  and [#51160690077](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51160690077)
  were in progress at this snapshot. Strict DEC-086 still reports 11 denied
  scanner dependencies (10 MPL-2.0 and one BSD-2-Clause-Views); no exception,
  ignore or allowlist relaxation was introduced.
- **Agent #94 evidence:** Head
  `23f1a08332fe678118ffafb63b959f4b982faa67`. Exact-head docs-only PR and push
  checks [#51159959769](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51159959769)
  and [#51159925473](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51159925473)
  passed. This validates the evidence documentation only, not the archived
  runtime/heartbeat patches.
- **Archived runtime/heartbeat patches:** Preserve both hashes and the full
  separate/combined/#87-overlap Windows validation audit in Agent #94.
  Runtime-only and heartbeat-only candidates had known failures; combined #89
  and #87-overlap candidates passed Windows full tests, with fixture/platform
  skips still recorded. Linux vet and test-binary cross-compilation are not
  native Linux execution. Native Linux and exact packaged pinned-NATS validation
  remain required.
- **Current implementation review surfaces:** Agent #90 CA ownership/DACL
  hardening passed all 6/6 exact-head checks
  ([run 51134242063](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51134242063));
  Agent #91 heartbeat test passed all 6/6
  ([run 51132825992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132825992)).
  They remain draft and must be reconciled with #87/#89 and archived #94
  patches, then independently reviewed.
- **CRL work:** Server #196 paired with Agent #89, then stacked Server #197.
  Exact native validation was recorded in their owning PRs; independent review
  remains outstanding.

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
  `eebe63c4cf4b148136888aaf69b114a12226a507`. Unix requires the CA bundle
  owner to be root or effective Agent UID and fails closed if owner metadata is
  unavailable. Windows validates opened-handle owner/DACL, inherited/explicit
  ACE negatives, trusted-owner positives, missing-reader rejection and
  missing-state-key no-mutation. Exact-head validation passed 6/6 (run 51134242063).
- **Heartbeat test synchronization:** Agent #91
  `2ca9699a8e3e366b83e9edf4344bf9473f26029b`. Test-only change waits for two
  delivered NATS heartbeats with a bounded timeout and joins the worker before
  checking state. Exact-head validation passed 6/6 (run 51132825992).

## Scanner and policy boundary

Agent [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains
draft/open and fails the strict DEC-086 supply-chain gate. The findings include
ten MPL-2.0 and one BSD-2-Clause-Views scanner-tool dependency. Do not add
ignores/allowances, alter dependencies, or weaken license policy without an
explicit owner-approved disposition.

No CRL maximum-age or established-session termination policy was introduced.
Those remain owner/security decisions under [#107](https://github.com/gitarman94/Euryphos/issues/107).

## External dependencies and architecture guardrails

Owner workstation trust/restart evidence remains outstanding. Complete
workstation W1/W2, then full Debian 13/systemd Server qualification with SELinux
Enforcing under [#22](https://github.com/gitarman94/Euryphos/issues/22), then
separate-host Agent qualification under
[#53](https://github.com/gitarman94/Euryphos/issues/53). Do not advance #53
before #22. The W2 procedure is a review draft only; it is not approved or run.

The supported small-fleet profile remains one Server with Master, local SQLite
and mandatory co-located NATS. Agents connect outbound via NATS WSS/TLS on the
selected IPv4 TCP 443 endpoint; native NATS remains loopback-only and Master
HTTPS uses a non-colliding address/port. Agents do not use SSH or HTTPS fallback.
Preserve TLS 1.3 hybrid-PQC enforcement without classical fallback. The installer
operator runbook remains DRAFT; no approval or owner-host acceptance is implied.

See [TRANSFER_RECONCILIATION_20261222.md](TRANSFER_RECONCILIATION_20261222.md)
and [CONTINUATION_20261222.md](CONTINUATION_20261222.md) for preserved transfer
details and the still-unimplemented Sections 3–10.
