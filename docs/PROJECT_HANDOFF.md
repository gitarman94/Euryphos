# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-27 (Server `main` at `38106330d6cbf999dea4b786b35f8c7e9e2ebe89`; #204 open/draft at `6fabb1eeb8f519f3cedb19ca9e57c8634438028e`; #205 PR branch at `fac6afb7059e8f58e4fa6f03711df540fe2ae4a7`, implementation/test source at `6838c872be6d4365920cfbe201177307c84fcfe3`; Agent `main` at `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`; exact-head implementation push/PR Go, supply-chain, pinned-NATS, hybrid SSH and Debian 13/systemd installer workflows all passed; documentation-head checks are running; independent review and owner-host qualification remain outstanding). Read [AGENTS.md](../AGENTS.md) and the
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

Server PR [#201](https://github.com/gitarman94/Euryphos/pull/201) is merged to `main` at `544120dda5b5cf016e8bf466fc78edffd498f5e1`. It caps certificate-authenticated NATS user-JWT expiry at the earliest verified-chain `NotAfter`. Corrective draft [#202](https://github.com/gitarman94/Euryphos/pull/202) at `1ac052c76d21d989b2dfa8bea39f3f677a0def46` subtracts one second for NATS Server v2.15.3's whole-second expiry timer; its exact-head checks passed.

Independent external review of #201/#202 remains absent. Development continues in draft PRs at the owner's direction; this does not imply independent review, merge approval, security sign-off or production readiness.

Server registry PR [#204](https://github.com/gitarman94/Euryphos/pull/204) is open/draft at `6fabb1eeb8f519f3cedb19ca9e57c8634438028e`, based on #202. It adds durable certificate-authenticated session registration with exact identity/current-CRL revalidation before and after storage, non-secret SQLite metadata, full-width uint64 CID representation and bounded cleanup.

Server active-session enforcement PR [#205](https://github.com/gitarman94/Euryphos/pull/205) is open/draft at exact code head `6838c872be6d4365920cfbe201177307c84fcfe3`, stacked on #204. It provisions protected `nats-control` and dynamic `EURYPHOS_SYSTEM` with no static users. `nats-auth` remains the sole `auth_users` bypass; control passes through the CRL-aware auth callout. The callback validates the exact protected control certificate, current direct issuer and protected CRL, then issues a JWT limited to the signed current broker's KICK subject and private inbox replies. The control session is stored/revalidated through the same durable registry as Agent and Master sessions. KICK is targeted only at the exact broker generation that issued the recorded CID.

The stack also includes migration v35 for the control identity while preserving existing registry records/indexes; responder-first startup and control reconnection after auth responder restart; pinned NATS v2.15.3 missing-CID handling (code 500 and exact broker description) with bounded registration grace/stale-row cleanup; and consistent protected control identity validation in both NATS activation paths. Setup's strict NATS configuration receipt requires the exact control SPIFFE identity and a single current-broker KICK capability, rejecting wildcard/additional permissions.

**Live broker-process restart regression:** Commit [`9209c3f3275e`](https://github.com/gitarman94/Euryphos/commit/9209c3f3275ef56f3b0b143c59fcb3bf5a947c74) adds the live pinned-broker test. It records the pre-restart broker NKey/control CID, restarts the actual NATS process, requires control and Master to reconnect under a different server NKey with new durable session rows, proves the old-generation CID is rejected before a KICK request, and verifies reconciliation removes old-generation rows. The regression passed again as part of current-head pinned NATS [#52126545665](https://github.com/gitarman94/Euryphos/actions/runs/52126545665).

**Additional Server TLS consumer regression:** `cmd/euryphos-server/tls_runtime_crl_linux_test.go` exercises the protected Master browser HTTPS and Agent API mTLS serving-certificate handshake-refresh callbacks. Missing protected CRL fails closed; a current signed CRL allows the configured TLS callbacks; publishing a higher-numbered CRL revoking one serving certificate rejects its subsequent handshake callback while leaving the unrelated active certificate accepted; revoking the second then rejects its callback too. This is callback-level coverage for **new TLS handshakes**, not a socket-level test and not evidence that already-open TLS connections are forcibly closed.

**Exact-head validation on #205 `6838c872be6d4365920cfbe201177307c84fcfe3`:**
- Push Go validation [#52126539483](https://github.com/gitarman94/Euryphos/actions/runs/52126539483) — passed.
- PR Go validation [#52126545637](https://github.com/gitarman94/Euryphos/actions/runs/52126545637) — passed.
- PR pinned NATS Agent/certificate lifecycle [#52126545665](https://github.com/gitarman94/Euryphos/actions/runs/52126545665) — passed, including the live broker-process restart and the control/Master generation assertions.
- Both Go runs include tests/vet, Server/PKI/Setup builds and Linux release packaging, Setup ML-DSA TLS/Chromium trust, workstation cross-compilation, supply-chain checks and supported distro prerequisites. Both also completed Debian 13/systemd disposable installer first-install/readiness, actual Setup over verified hybrid/composite SSH, and injected SSH loss with read-only recovery. Both OpenSSH 10.6p1 hybrid/composite interoperability jobs passed.

These are hosted CI/disposable-target results, not full-system owner-host acceptance. Owner workstation W1 browser-root import/removal and Setup restart/reconnect remain required, followed by Server #22 on a disposable full Debian 13/systemd VM or bare-metal host with SELinux Enforcing. Only after #22 may separate-host Agent #53 proceed. No physical W1/#22/#53, production or release qualification is claimed.

Independent review submissions and inline review-thread lists for #201/#202/#204/#205 remain empty. Keep #204/#205 draft. The implementation is scoped to the supported single-broker profile; multi-broker/cluster reconciliation remains separate under #171. No numeric Server CRL maximum age or refresh cadence is approved. The proposed 24-hour/15-minute values and blanket Agent 24-hour cutoff remain rejected. Freshness-deadline enforcement and the complete consumer-specific active-session matrix remain open under #107.

**Agent PR #102 — device HTTP mTLS CRL callback regression:** [PR #102](https://github.com/gitarman94/Euryphos-Agent/pull/102) remains open/draft at code head `6747ec7a4725bd087a99b8534f3f7883edbc6911`. It directly tests the callback installed by `newDeviceMTLSHTTPClientWithCRL`: missing protected Server CRL is denied, the active Server certificate is accepted with the current signed CRL, and the callback rejects a higher-numbered CRL revoking that certificate. Exact-head Agent push Go [#51812451634](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51812451634) and PR Go [#51812457174](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51812457174) passed. This is test-only; no Agent runtime or Server paired-workflow source pin changed. It does not close the remaining consumer matrix.

Server issue [#107](https://github.com/gitarman94/Euryphos/issues/107) remains open for independent review, remaining consumer-specific active-session/expiry/freshness/recovery coverage, numeric freshness policy approval and full-system disposable-host lifecycle/recovery evidence. Live single-broker process-restart/CID-generation coverage and the new TLS-listener handshake-refresh callback coverage are present and passed their exact-head tests; neither is a substitute for established-connection termination evidence.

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
