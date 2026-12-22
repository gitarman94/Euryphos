# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-22. Read [AGENTS.md](../AGENTS.md) and the
[Implementation Backlog](IMPLEMENTATION_BACKLOG.md) before continuing. Live
GitHub branches, PRs, issues and exact-head checks are authoritative.

## Authoritative source and gates

- Server `main`: `3afa20d6990912974ea238c84631ff9496ef8629`.
- Agent `main`: `23658c320f33d19acd055c323b9b533d9aa73e99`.
- Server docs PR [#195](https://github.com/gitarman94/Euryphos/pull/195) is
  draft/open. It carries the ZIP validation task at the top of the backlog, a
  sanitized transfer continuation, W2 review draft and cross-repository
  reconciliation.
- Agent [#93](https://github.com/gitarman94/Euryphos-Agent/pull/93) preserves
  scanner diagnostic tooling, stacked on Agent #86.
- Agent [#94](https://github.com/gitarman94/Euryphos-Agent/pull/94) preserves
  the original separate runtime/heartbeat patches and their structured
  validation audit, hashes and reconciliation notes.
- Gate 0 remains **OPEN**; Gate 1 remains **BLOCKED**. No PR merge, host
  qualification, release approval or production readiness is implied.

## Single next action — validate ZIP-preserved changes before integration

Follow Task 0 at the top of [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md).
Do not merge or overlay archived patches before exact-base/source-manifest
verification, validation-evidence verification, overlap review and independent
security/source review. Rerun only where the exact source, package or evidence
hash does not match the recorded candidate.

### Agent #93 — scanner diagnostic code

Current head: `06971adfc9137ada1291a6a93d5f763b3ba910a0`.

- Earlier exact-head runs [#51158820478](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51158820478)
  and [#51160705471](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51160705471)
  failed supply-chain evaluation because dependency-module scans requested
  go.mod updates under readonly mode. Per-target evidence was retained in
  artifacts [#17590441947](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51158820478)
  and [#17591150510](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51160705471).
- Head `a4f607e1` corrected the test harness's ERR trap, but still failed:
  the scanner-tool candidate was asked to include its own tests even though the
  intended scope excludes scanner upstream tests. Its reporting assertion then
  failed at line 150 because the fake scanner rejected that scope. The run's
  supply-chain artifact [#17592600570](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51162448327)
  retains complete Agent/scanner target logs. It confirms the dependency
  package-pattern scan still needs go.mod updates with `-mod=readonly`.
- Head `28e249b4` aligned test scope by including Agent product tests and
  excluding scanner-tool upstream tests. Its validation found one additional
  harness assertion that read the combined stderr file before it exists on an
  early failure; the output is correctly preserved in
  `project-go-licenses.stderr`. The assertion was corrected at current head
  `06971adf`; exact-head push [#51163437643](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51163437643)
  was pending at the last live check. Earlier exact-head push/PR checks remain
  red at the prior heads; do not treat the current candidate as green yet.
- The original strict Syft/Grant gate is unchanged and still reports 11 denied
  scanner dependencies (10 MPL-2.0 and one BSD-2-Clause-Views). No ignore,
  allowlist or policy exception was added. #93 is diagnostic tooling, not a
  policy-approved replacement or a green supply-chain result.

### Agent #94 — preserved original patches and evidence

Current head: `23f1a08332fe678118ffafb63b959f4b982faa67`.

Exact-head docs-only push/PR checks [#51159925473](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51159925473)
and [#51159959769](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51159959769)
passed. This verifies documentation/evidence only; it does not validate the
archived runtime/heartbeat patches.

Original runtime and heartbeat patches, four structured Windows audit
JSON records, outcome summaries, source hashes and per-run evidence hashes are
preserved in `docs/reconciliation/2026-12-22/` in Agent #94. The audit
distinguishes known runtime-only/heartbeat-only Windows failures from combined
#89 and #87-overlap Windows passes; full Windows suites retain fixture/platform
skips.

The original Agent-specific handoff is also preserved in
`AGENT-PROJECT-HANDOFF-TRANSFER.md`. It records four separate native Linux
amd64 Go 1.27.5 fixture runs: baseline [#51093120057](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093120057),
runtime-only [#51093165572](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093165572),
heartbeat-only [#51093184086](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093184086),
and combined [#51093203723](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093203723).
The handoff reports focused/full/vet and heartbeat x100 passing for these
fixtures. It also records a pinned-NATS packaged candidate run
[#51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009),
artifact [17562116450](https://github.com/gitarman94/Euryphos/actions/runs/51093424009/artifacts/17562116450),
where the combined Agent package passed Server lifecycle/rotation and both
Agent pinned-NATS tests with no live-run skips against NATS 2.15.3. This is
historical unsigned diagnostic evidence, not a policy-approved release, owner
host acceptance or independent review; verify the archive and inner tar hashes
before reusing it. No Windows device-mTLS parity claim is made.

### Current implementation PRs to reconcile, not duplicate

- Agent #90 broker CA owner/DACL hardening:
  `eebe63c4cf4b148136888aaf69b114a12226a507`; exact-head 6/6 checks passed
  ([run 51134242063](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51134242063)).
- Agent #91 deterministic heartbeat regression:
  `2ca9699a8e3e366b83e9edf4344bf9473f26029b`; exact-head 6/6 checks passed
  ([run 51132825992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132825992)).
- Agent #87 HTTP compatibility retirement remains the overlap review surface.
- Server #196 / Agent #89 is the current CRL consumer regression pair.
  Server #197 is stacked on #196 and adds protected CRL write serialization
  plus revoked-Master new-session rejection. Their native validation is recorded
  in the owning PRs; independent review remains outstanding.

Do not create duplicate source PRs for changes already represented by #90/#91.
Replay the original #94 patches only in clean worktrees at the exact recorded
baselines and compare against #87/#89/current PR heads.

## Scanner and policy boundary

Agent [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains
draft/open and fails the strict DEC-086 supply-chain gate. The findings include
ten MPL-2.0 and one BSD-2-Clause-Views scanner-tool dependency. Do not add
ignores/allowances, alter dependencies, or weaken license policy without an
explicit owner-approved disposition.

No CRL maximum-age or established-session termination policy was introduced.
Those remain owner/security decisions under
[#107](https://github.com/gitarman94/Euryphos/issues/107).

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
and [CONTINUATION_20261222.md](CONTINUATION_20261222.md) for transfer details
and the still-unimplemented Sections 3–10.
