# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-23. Read [AGENTS.md](../AGENTS.md) and the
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

Current head: `1a266788ced90b1b5cb2d8943cf0ffab04aefc1e`.

- Exact-head push run [#51300558385](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385): `validate` and `windows-process-tree` passed; `supply-chain` failed. The full fail-closed diagnostic/reporting test harness now passes after two test-only corrections: newline-delimited fake-scanner output and safe capture of the expected non-zero competing evaluator `wait`.
- Candidate pinned go-licenses v2.0.1 evaluation is **not complete**. Agent and scanner dependency scans fail for linux/amd64, windows/amd64 and darwin/arm64 because go-licenses requests go.mod updates while `-mod=readonly` is enforced. Agent first-party package discovery also reports packages without a discovered license. Reports and per-target exits are retained in [artifact #17649336354](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17649336354), SHA-256 `7bf9be055168914df9b496c119c2cbb78cb69b802f1098e2ea998d080eb684da`.
- The authoritative Syft/Grant DEC-086 gate independently fails with 11 denied scanner dependencies (10 MPL-2.0 and one BSD-2-Clause-Views); project dependency and govulncheck license subchecks pass. Full supply-chain reports are retained in [artifact #17648467884](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17648467884), SHA-256 `dd04b52df026626f9aa6d4d307946bfa554deaeea39986ce123393c3e26ea7a0`.
- No dependency, scanner policy, allowlist or ignore was changed. #93 remains diagnostic-only and stacked on #86; it does not satisfy DEC-086 or authorize a scanner replacement/merge.

### Agent #94 — preserved original patches and evidence

Current head: `3874d49042cbfdf5cdfaab3842e8c63d631aaf0f`.

Exact-head docs-only push/PR checks [#51159925473](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51159925473)
and [#51159959769](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51159959769)
passed. This verifies documentation/evidence only; it does not validate the
archived runtime/heartbeat patches.

Original runtime and heartbeat patches, four structured Windows audit
JSON records, outcome summaries, source hashes and per-run evidence hashes are
preserved in `docs/reconciliation/2026-12-22/` in Agent #94. The audit
distinguishes runtime-only/heartbeat-only Windows failures from combined #89
and #87-overlap Windows passes; the combined and overlap Windows full suites
retain 36 and 30 fixture/platform skips respectively. These skips are not
passes.

The four native Linux/amd64 Go 1.27.5 fixture artifacts were downloaded and
their internal `EVIDENCE.sha256` manifests independently checked: each
manifest verifies all 51/51 entries. Baseline [#51093120057](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093120057)
uses Agent main `23658c320f33d19acd055c323b9b533d9aa73e99`; runtime-only
[#51093165572](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093165572)
uses `6aa60e7f3894427bf0524cd035f7942201801f7c`; heartbeat-only
[#51093184086](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093184086)
uses `ca14d860e0b9ef00a58b5090d1c45680a435b951`; combined #90+#91
[#51093203723](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093203723)
uses `841454b88b40e9209044d7c8619ee93cda80ce76`. Each recorded focused tests,
full `go test ./...`, heartbeat x100 and `go vet ./...` with exit 0 and no
deadline. File-blob checks match the runtime-only fixture to current Agent #90,
the heartbeat-only fixture to current Agent #91, and the combined fixture to
both PR heads. These native Linux artifacts do not include the #87 overlap.

The paired package candidate [#51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009),
artifact [#17562116450](https://github.com/gitarman94/Euryphos/actions/runs/51093424009/artifacts/17562116450),
was downloaded and verified: outer SHA-256
`a915efce1d924a64a1e8da3197f510370fc532e2ac34d11eb0a4163b6f471df8`;
all 79/79 entries in its `EVIDENCE.sha256` match; inner package
`SHA256SUMS`, the Agent tarball candidate hash and NATS v2.15.3 archive
checksum match. The recorded Agent bootstrap/Force Cancel and Server CRL
rotation/end-to-end tests passed, all commands exit 0, no deadline and no
live-run skip. This output explicitly remains unsigned diagnostic evidence
(`acceptedPackage:false)); it is not an approved package/release, license
acceptance, owner-host acceptance or independent review.


### Current implementation PRs to reconcile, not duplicate

- Agent #90 broker CA owner/DACL hardening:
  `0239653895c11f421901c11c08808fcabdbb7b10`; exact-head PR Go, Windows process-tree, supply-chain and actionlint checks passed
  ([Go run 51196476005](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196476005), [actionlint run 51196475897](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196475897)); matching push checks passed as well.
- Agent #91 deterministic heartbeat regression:
  `2ca9699a8e3e366b83e9edf4344bf9473f26029b`; exact-head PR and push Go validation, Windows process-tree and supply-chain checks passed
  ([PR run 51132825992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132825992), [push run 51132798072](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132798072)).
- Agent #87 HTTP compatibility retirement remains the overlap review surface. The current branches share changed files: #87 and #90 both modify `.github/workflows/go.yml`, `README.md` and `cmd/euryphos-agent/state_journal_test.go`; #87 and #91 both modify `cmd/euryphos-agent/cycle_test.go`. The existing Linux combined fixture is #90+#91 over main, not over #87. Rebase/resolve these common files deliberately and execute the resulting #87+#90+#91 combination natively before integration.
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
