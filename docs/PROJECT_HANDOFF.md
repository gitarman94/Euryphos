# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-25 (Server `main` at `38106330d6cbf999dea4b786b35f8c7e9e2ebe89`; #204 open/draft at `6fabb1eeb8f519f3cedb19ca9e57c8634438028e`; #205 open/draft at `0c7499a46c9e6e3f4fc173f7393b2e1dd02d990b`; Agent `main` at `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`; exact-head CI for the latest #205 commit is running after a pinned-NATS response fix; independent review remains outstanding). Read [AGENTS.md](../AGENTS.md) and the
[Implementation Backlog](IMPLEMENTATION_BACKLOG.md) before continuing. Live
GitHub branches, PRs, issues and exact-head checks are authoritative.

## Authoritative source and gates

- Server CRL consumer/source integration is now on `main`: PR #196 merged as `c8305e5db9830168bed95f25272a5a0e18a38a08`; the protected CRL serialization/revoked-Master-new-session changes from stacked PR #197 were integrated to `main` by PR #198 as `5108ee591e089a68365c4fae1a2bf7b2cfa3d459`. The original #197 merge commit `6544db907415c1167bffd09591bb325f56d8958d` was on its stack base, not `main`; #198 is the authoritative main integration.
- Agent CRL regression PR #89 is merged as `e40ecf90b2b3db5c8f85777b77c147ce6eea3b5d`; it adds test coverage only and does not change Agent runtime behavior. Server's paired CRL diagnostic workflow is now on Server `main` (`1a4106f6045957c715b315ae8e1eb83e27021384`) and pins that Agent source. Exact-main run [#51350187356](https://github.com/gitarman94/Euryphos/actions/runs/51350187356) passed the native NATS client, protected CRL, Server CRL and Agent CRL checks, full suites/vet, and live Agent/Server tests against NATS 2.15.3. Retained artifact [#17669662722](https://github.com/gitarman94/Euryphos/actions/runs/51350187356/artifacts/17669662722), SHA-256 `14c26378a40f7ab45b5b094efaf7460b04002de5fab202433ab536e173c8c435`. This remains automated test evidence only.
- Documentation PR #195 remains merged as `2ab55de5d7984197b49ef02b945a826198a458f3`; its backlog, handoff, alpha-plan and preservation updates remain on `main`.
- Agent paired-integration source pin: `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec`. Agent `main` is `cac3b073c716fa82346a267fe6e4a4790ab4a3e4` (24 commits ahead, zero behind). The delta includes README/documentation plus Agent CRL-test changes in `device_revocation_test.go` and `nats_crl_test.go`; no production/runtime source changed. The Server workflow pin remains unchanged pending review and acceptance.
- Server docs PR [#195](https://github.com/gitarman94/Euryphos/pull/195) merged
  as `2ab55de5d7984197b49ef02b945a826198a458f3`. Its documentation-only changes
  now live on `main`: pending backlog order, alpha test/runbook synchronization,
  sanitized transfer continuation, W2 review draft and preservation-gap register.
- Agent [#93](https://github.com/gitarman94/Euryphos-Agent/pull/93) preserves
  scanner diagnostic tooling, stacked on Agent #86.
- Agent [#94](https://github.com/gitarman94/Euryphos-Agent/pull/94) preserves
  the original separate runtime/heartbeat patches and their structured
  validation audit, hashes and reconciliation notes.
- Gate 0 remains **OPEN**; Gate 1 remains **BLOCKED**. The CRL source/test stack is merged, but this does not establish active-session termination, numerical freshness policy, host qualification, release approval or production readiness.

## Single next action — run the current-main installer and Server alpha

Use the current-main Setup install-test candidate from [run #51321058327](https://github.com/gitarman94/Euryphos/actions/runs/51321058327), artifact [#17658446350](https://github.com/gitarman94/Euryphos/actions/runs/51321058327/artifacts/17658446350). Its Setup source pin is `486fbd2bd96d8acdd409700833408a78cf036236`; the archive SHA-256 is `0d455650bf98f935945bdbdcf84b68db9b37cccd8737054e613055a5ac06ad4d`. The workflow verified the clean source pin, internal executable checksums, formats and Linux help; exact-main Go/supply-chain, Setup browser trust, Debian 13/systemd container installer, hybrid/composite SSH and seven minimal-image checks passed. Paired live NATS [#51321058588](https://github.com/gitarman94/Euryphos/actions/runs/51321058588) passed. This is an unsigned disposable test candidate, not an owner-host test or production build.

**Next owner sequence:** W1 actual workstation trust import/fingerprint/removal and Setup restart/reconnect; then full Debian 13/systemd/SELinux-Enforcing Server #22 with Master + local SQLite + co-located NATS, activation/readiness, failure/rollback/interruption, SSH-loss/read-only recovery and actual reboot. Only after #22 passes proceed to one, then five, separate Agents under #53. The earlier artifact `17453811376` / source `fb829a5a` is superseded because it predates the NATS listener numeric-port normalization correction now in main.

Agent #96 passed combined #87/#90/#91 CI, including the 100-iteration native
Linux heartbeat regression. It remains validation-only; it is not a prerequisite
for the Server-only W1/#22 test and does not replace source review or #97's
license scan.

Agent [#97](https://github.com/gitarman94/Euryphos-Agent/pull/97) corrects the
false-green dependency-license scan. Current PR head is
`0a894cc157995ae300a247bc1c457bf6fe3d502f`; its code head is
`d133882c635eb4d3cc60307713d99116b85bc828` (the final handoff commit changes
documentation only). Exact push [#51308350356](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308350356)
and PR [#51308362993](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308362993)
checks complete: `validate` and `windows-process-tree` passed; `supply-chain`
failed only at the intended Grant license-policy gate after all scan guards
passed.

The verified scan covers all 356 pinned Go modules, 356 unique PURLs and exact
module-name/version parity. Root-only license evidence (no recursive cache
lookup) was staged for 352 modules; four had no root license files. Syft found
22 unique license expressions. Grant evaluated 356 packages: 329 allowed, 27
denied and 4 unlicensed. Denials include ten MPL-2.0 packages,
`howett.net/plist@v1.0.1` (BSD-2-Clause-Views) and additional unknown/LicenseRef
or other denied expressions. The four unlicensed module IDs exactly match the
four Syft `NOASSERTION` Go-module IDs. Govulncheck exited 0. Artifact
[#17652775959](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308350356/artifacts/17652775959)
SHA-256:
`ab631b5de79c109248fd064203d981a7f8d4083bffea06bb1419122945b6dde7`.
The artifact bytes and 356-row source map, SPDX, version parity and unlicensed
ID parity were verified. The Grant failure is correct and mandatory; no
DEC-086 policy, allowlist, ignore, dependency or license exception changed.
The owner must provide a disposition for every denied/unlicensed module before an Agent package can be accepted for #53 or release; this does not block the Server-only W1/#22 installer alpha.

Independent review of #90/#91 and the scanner source/evidence selection in #97
remains outstanding. The #87 Windows overlap audit retains 30 skips; those are
not passes. Do not merge any source or validation-only draft or bypass external
review, owner policy or host gates.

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
(`acceptedPackage:false`); it is not an approved package/release, license
acceptance, owner-host acceptance or independent review.


### CRL consumer status — merged to main

Server [PR #196](https://github.com/gitarman94/Euryphos/pull/196) is merged to `main` as `c8305e5db9830168bed95f25272a5a0e18a38a08`. It adds fail-closed CRL consumer validation across the Master and dedicated auth responder NATS TLS clients, the disk-backed Master authenticator, device authorization, and the Agent broker-verification regression pair. The production-path test `TestAuthenticateNATSMasterUsesProtectedCurrentCRL` exercises the real protected-store loader with no callback override: active Master accepted, revoked Master rejected after CRL publication, missing CRL rejected.

The protected CRL serialization increment was originally stacked as [PR #197](https://github.com/gitarman94/Euryphos/pull/197) on the #196 feature branch. Its first merge commit `6544db907415c1167bffd09591bb325f56d8958d` was therefore on that branch, not `main`. The five-file source/test diff was then integrated to current `main` by [PR #198](https://github.com/gitarman94/Euryphos/pull/198), merged as `5108ee591e089a68365c4fae1a2bf7b2cfa3d459`. It serializes protected CRL read/compare/publish with a root-only sidecar lock, enforces monotonically increasing CRL numbers under concurrent writers, rejects adversarial lock-file states, and retains the explicit `RevokedMasterNewSession` pinned-NATS denial test.

Agent [PR #89](https://github.com/gitarman94/Euryphos-Agent/pull/89) is merged to Agent `main` as `e40ecf90b2b3db5c8f85777b77c147ce6eea3b5d`. It isolates the NATS broker CRL negative regression tests from the transitional HTTP fixture; it adds no Agent production/runtime code.

Exact-head validation for the merged candidate tree passed:
- Server #196 Go [#51336246991](https://github.com/gitarman94/Euryphos/actions/runs/51336246991) and live NATS [#51336246959](https://github.com/gitarman94/Euryphos/actions/runs/51336246959).
- Server #197/#198 Go [#51336267914](https://github.com/gitarman94/Euryphos/actions/runs/51336267914), live NATS [#51336268005](https://github.com/gitarman94/Euryphos/actions/runs/51336268005), and exact-source paired native CRL diagnostic [#51336257866](https://github.com/gitarman94/Euryphos/actions/runs/51336257866). The diagnostic covered 96 concurrent CRL sequence candidates, lock-file adversarial cases, production disk-backed Master authentication, CRL consumer tests x10, full Server/Agent suites and vet, and pinned NATS 2.15.3 live Agent/Server lifecycle including revoked-Master new-session denial.
- Agent #89 original Go push [#51101283273](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51101283273); the paired native diagnostic used the exact Agent test-source head `36be92b7a42921eb3aa1e2a230e53aaaf18a06af`. The merged Agent main commit `e40ecf...` retains that same Agent test/runtime tree while carrying the later current-main handoff.

The merges do **not** complete Server issue [#107](https://github.com/gitarman94/Euryphos/issues/107). The explicit new-session test proves denial on a subsequent connection, not termination of an already-authenticated connection. Owner-confirmed termination behavior for confirmed revocation, certificate expiry and exceeding the configured CRL freshness deadline remains unimplemented/untested across applicable active sessions. The numeric Server-side freshness maximum and refresh cadence remain unapproved. CRL retrieval/validation failure must not be mislabeled as confirmed revocation. Full disposable Debian 13/systemd CRL lifecycle qualification also remains open.

### CRL active-session enforcement — current checkpoint

Server PR [#201](https://github.com/gitarman94/Euryphos/pull/201) is merged to `main` at `544120dda5b5cf016e8bf466fc78edffd498f5e1`. It caps certificate-authenticated NATS user-JWT expiry at the earliest verified-chain `NotAfter`. Corrective draft [#202](https://github.com/gitarman94/Euryphos/pull/202) at `1ac052c76d21d989b2dfa8bea39f3f677a0def46` subtracts one second for NATS Server v2.15.3's whole-second expiry timer; exact-head push/PR Go and pinned-NATS workflows passed (push #51412812838, PR Go #51412824070, NATS #51412824035).

The independent review of #201/#202 remains absent. Source development continues in draft PRs at the owner's direction; this does not imply independent review, merge approval or production readiness.

Server PR [#204](https://github.com/gitarman94/Euryphos/pull/204) is open/draft at `6fabb1eeb8f519f3cedb19ca9e57c8634438028e`, based on the corrective #202 branch. It adds durable certificate-authenticated session registration with pre/post CRL and identity revalidation, non-secret SQLite metadata, a full-width uint64 CID representation and bounded cleanup.

Server PR [#205](https://github.com/gitarman94/Euryphos/pull/205) is open/draft at code head `94acc4653bf739336ca1bff1aa423bf94a785e3a`, stacked on #204. It provisions the distinct protected `nats-control` identity and the `EURYPHOS_SYSTEM` system account. The account has no static users: the control certificate must pass through the CRL-aware auth callout. `nats-auth` remains the sole `auth_users` bypass. After validating the exact active control certificate, direct issuer and protected current CRL, the callback issues a user JWT into `EURYPHOS_SYSTEM` limited to publish `$SYS.REQ.SERVER.<signed-current-server-id>.KICK` and subscribe to inbox replies only. The control session is stored and revalidated through the durable registry like Agent and Master sessions. The Server watches the protected CRL, reconciles only serials from a verified current CRL, and targets KICK to the exact broker process ID and client connection ID recorded by the auth callout. The live pinned-NATS integration exercises established Agent and Master session disconnect and denies subsequent authentication.

Exact-head review found and fixed these issues:
- NATS activation now loads the protected `nats-control` key/certificate, validates it against the current protected CRL, and renders the approved configuration with the control identity. This corrects the mismatch between `configure-nats` output and activation-side expected configuration.
- Pinned NATS Server v2.15.3 reports `no such client or leafnode id` from the KICK system-request wrapper with error code 500, not 404. The missing-CID classifier matches the actual pinned response and has unit coverage. A 10-second registration grace retains a newly authenticated record during the broker's client-map registration window; after that, a broker-confirmed absent CID is pruned so stale rows cannot starve later KICK candidates. This is registry race handling, not CRL freshness policy.
- The previous draft placed `nats-control` in `auth_users` and configured it as a static account user. Both are authentication bypasses, contrary to the broker-boundary requirement. The current code removes the static user, leaves only `nats-auth` in `auth_users`, and sends `nats-control` through the certificate/CRL callback before JWT issuance. Config and authorizer regressions cover the sole-bypass rule, exact identity, narrow system-account permissions and revoked-control denial.

The documentation-synchronized #205 head is `0c7499a46c9e6e3f4fc173f7393b2e1dd02d990b`. Exact-head push Go [#51807754415](https://github.com/gitarman94/Euryphos/actions/runs/51807754415), PR Go [#51807757419](https://github.com/gitarman94/Euryphos/actions/runs/51807757419) and pinned-NATS integration [#51807757360](https://github.com/gitarman94/Euryphos/actions/runs/51807757360) are pending/queued; confirm all three on this head before recording success.

The PR #204/#205 review submissions and inline review-thread lists are empty. Keep both drafts open pending exact-head acceptance and independent review of #201/#202. The current implementation is for the supported single-broker profile only; multi-broker/cluster reconciliation remains under #171. No numeric Server CRL maximum age or refresh cadence is approved. The proposed 24-hour/15-minute values and blanket Agent 24-hour cutoff remain rejected. No freshness-deadline enforcement, full consumer matrix, or disposable full-system Debian 13/systemd qualification is claimed.

Server issue [#107](https://github.com/gitarman94/Euryphos/issues/107) remains open for the remaining consumer matrix, restart/recovery evidence, numeric freshness policy approval and full disposable-host qualification. The W1 owner-workstation trust lifecycle and Server #22 full-system Debian 13/systemd qualification remain the first owner-operated alpha task; the separate Agent #53 host gate remains downstream of #22.


### Current implementation PRs and review order

- Agent #96 is a **validation-only draft** at `ccd9533985433c5f95841610fe0e95ca3f3eb765`. Exact-head push/PR Go validation and actionlint passed: Go [#51304684925](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304684925) / [#51304695952](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304695952), lint [#51304685014](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304685014) / [#51304696036](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51304696036). Its native Linux heartbeat x100 step, NATS-only source guard, full tests, vet, pinned-NATS bootstrap, Linux packaging, cross-builds, Windows DACL/state-key and process-tree checks passed. Its supply-chain job was a false-green empty scan, corrected separately in #97; do not reuse it as license evidence.
- Source PR heads remain Agent #87 `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e`, #90 `0239653895c11f421901c11c08808fcabdbb7b10`, and #91 `2ca9699a8e3e366b83e9edf4344bf9473f26029b`. #96 validates the combined code tree but does not resolve external review or the 30 Windows overlap skips. Keep source PRs open/draft pending independent review.
- Agent #97 is draft and open at `0a894cc157995ae300a247bc1c457bf6fe3d502f`; its tested code head is `d133882c635eb4d3cc60307713d99116b85bc828` (the final PR commit only synchronizes documentation). Latest exact-head push/PR runs [#51308923831](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308923831) / [#51308933367](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308933367) pass Go validation and Windows process-tree; supply-chain fails at the mandatory Grant policy gate. The current log confirms 356 packages: 329 allowed, 27 denied and four unlicensed. No policy modification is approved; owner disposition and independent review remain open.
- Agent #94 preserves the transfer records and original patches. Four native Linux artifacts cover baseline, #90-only, #91-only and #90+#91; not #87. Windows #87-overlap evidence has 30 skips, including TLS/CRL/mTLS; skips are not passes. The preservation-gap register still lists the missing raw transfer archive and source snapshots.
- Server #196 and the #197 changes are merged to Server `main` through #196 and #198; Agent #89 is merged to Agent `main`. The exact-head checks and native evidence are summarized in **CRL consumer status — merged to main** above. The older Server #181 / Agent #78 drafts remain historical candidates only; do not merge them over the integrated source.


Do not create duplicate source PRs or replay archived patches outside exact-source worktrees. Documentation PR #195 and CRL PRs #196/#198 plus Agent #89 are merged. These merges do not imply CRL active-session enforcement is complete, no freshness values are approved, and no trust change, production approval, host qualification or release is implied.


## Scanner and policy boundary

Agent [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains
draft/open and fails the strict DEC-086 supply-chain gate. The findings include
ten MPL-2.0 and one BSD-2-Clause-Views scanner-tool dependency. Do not add
ignores/allowances, alter dependencies, or weaken license policy without an
explicit owner-approved disposition.

Owner-confirmed CRL/session semantics are recorded in
[#107](https://github.com/gitarman94/Euryphos/issues/107): confirmed revocation
and certificate expiry immediately terminate active sessions and deny new
authentication; exceeding the configured freshness deadline disconnects
sessions and denies new connections until a current valid CRL is obtained.
CRL retrieval/validation failure is not itself proof of revocation. The exact
numeric Server-side maximum age and refresh cadence remain unapproved; the
24-hour Agent-side hard cutoff was expressly rejected. The session behavior is
settled; implementing and testing it across every consumer remains work.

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
