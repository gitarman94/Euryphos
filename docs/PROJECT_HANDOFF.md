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

## Single next action — close scanner-integrity and evidence gates

Follow Task 0 at the top of [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md).
Agent #96 has passed combined #87/#90/#91 CI, including the 100-iteration
native Linux heartbeat regression. It remains a validation-only draft; do not
merge it or infer independent review from CI.

Agent [#97](https://github.com/gitarman94/Euryphos-Agent/pull/97) fixes the
false-green dependency-license scan. Current head:
`d133882c635eb4d3cc60307713d99116b85bc828`. Its previous exact-head
`bd92fb38a8c4298b0b5e1136a038944344109af2` passed Linux/Go validation and
Windows process-tree checks. The true scan found 356/356 Go module packages,
356 exact PURLs and exact package-name/version parity with the pinned module
map. Root-only license evidence is used (no recursive local/remote cache scan):
308 modules have one root evidence file, 43 have two, one has three, and four
have none. Syft reports 22 unique license expressions. Grant reports 329
allowed, 27 denied and 4 unlicensed; the four unlicensed packages exactly
match the four modules with zero root license evidence. Govulncheck exited 0.
The strict Grant gate fails, as intended, and no DEC-086 policy, allowlist,
ignore, dependency or exception was changed. The downloaded push artifact
[#17652161426](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51307347715/artifacts/17652161426)
has SHA-256
`b34151e1c34758b3513de5993957ab751725ae9500dfa97cf8440652394629d5`;
356/356 module names/versions match and the artifact bytes match the digest.
A final exact-ID regression guard compares zero-root-evidence module IDs to Syft `NOASSERTION` Go-module package IDs. The first selector attempt failed on the synthetic directory package, which has no Go `sourceInfo`; the selector was narrowed to Go PURLs and the expected module source path, and a local check against the retained SPDX artifact matched the four expected IDs. The corrected code is commit `abccf563a52c377709ec496aac90b335728c7828`; current PR #97 head also contains this handoff synchronization at `d133882c635eb4d3cc60307713d99116b85bc828`. Exact-head push run [#51308350356](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308350356) is in progress. Do not call the latest head validated until both exact-head push and PR checks complete.

### Agent #93 — separate go-licenses diagnostic

Current head: `1a266788ced90b1b5cb2d8943cf0ffab04aefc1e`.

- Exact-head push run [#51300558385](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385): `validate` and `windows-process-tree` passed; `supply-chain` failed. The fail-closed reporting harness passes after the two test-only corrections for newline-delimited fake scanner records and expected concurrent-process rejection.
- Candidate pinned go-licenses v2.0.1 evaluation remains incomplete. Agent and scanner dependency scans request go.mod updates while `-mod=readonly` is enforced for linux/amd64, windows/amd64 and darwin/arm64. First-party Agent package discovery also reports packages without discovered license metadata. Reports are retained in [artifact #17649336354](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17649336354), SHA-256 `7bf9be055168914df9b496c119c2cbb78cb69b802f1098e2ea998d080eb684da`.
- #93 is diagnostic-only and stacked on #86; do not treat it as replacing the authoritative Syft/Grant scan or as satisfying DEC-086. No dependency, policy, allowance or ignore change was made.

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


### Current implementation PRs and review order

- Agent #96 is a **validation-only draft** at `ccd9533985433c5f95841610fe0e95ca3f3eb765`. Exact-head push/PR Go validation and actionlint passed: Go [#51304684925](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304684925) / [#51304695952](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304695952), lint [#51304685014](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304685014) / [#51304696036](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304696036). Its native Linux heartbeat x100 step, NATS-only source guard, full tests, vet, pinned-NATS bootstrap, Linux packaging, cross-builds, Windows DACL/state-key and process-tree checks passed. Its supply-chain job was a false-green empty scan, corrected separately in #97; do not reuse it as license evidence.
- Source PR heads remain Agent #87 `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e`, #90 `0239653895c11f421901c11c08808fcabdbb7b10`, and #91 `2ca9699a8e3e366b83e9edf4344bf9473f26029b`. #96 validates the combined code tree but does not resolve external review or the 30 Windows overlap skips. Keep source PRs open/draft pending independent review.
- Agent #97 is draft and open at `14c231fb731cf38613ecbee2f303ccc66c2ed7ca`; it corrects the SBOM module graph and root-license evidence scope. Previous head `bd92fb...` validates all 356 module/package entries; Grant remains red with 27 denied and four unlicensed. The current guard and exact-head PR/push checks remain pending. No policy modification is approved.
- Agent #94 preserves the transfer records and original patches. Four native Linux artifacts cover baseline, #90-only, #91-only and #90+#91; not #87. Windows #87-overlap evidence has 30 skips, including TLS/CRL/mTLS; skips are not passes. The preservation-gap register still lists the missing raw transfer archive and source snapshots.
- Server #196 / Agent #89 is the CRL consumer regression pair. Exact-pair run [#51101299219](https://github.com/gitarman94/Euryphos/actions/runs/51101299219) passed; artifact [#17566206500](https://github.com/gitarman94/Euryphos/actions/runs/51101299219/artifacts/17566206500) was downloaded and verified (108 evidence hashes). Stacked Server #197 has 24/24 checks green and exact-pair run [#51108012615](https://github.com/gitarman94/Euryphos/actions/runs/51108012615) passed; artifact [#17567647621](https://github.com/gitarman94/Euryphos/actions/runs/51108012615/artifacts/17567647621) was verified (114 evidence hashes), including concurrent CRL write and revoked-Master new-session denial. Both PRs remain drafts; independent reviews and owner freshness/session decisions remain outstanding.

Do not create duplicate source PRs or replay archived patches outside exact-source worktrees. No PR merge, policy acceptance, trust change, production approval, host qualification or release is implied.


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
