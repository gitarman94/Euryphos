# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-19  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Current installer artifact:** an unsigned, source-pinned Setup test candidate is available from Server PR #194 at artifact `17316474131` (exact source `6775c2e60a1c3365956059a3b42aa0f0b08c1d7a`). It is test-only; the operator runbook remains DRAFT and owner-run testing is not authorized until approval.

## NATS-only Agent transport workstream — issue #173

**Live stack:** Server PR #194 (`feat/nats-only-server-transport-20261219`) is open/draft at `6775c2e60a1c3365956059a3b42aa0f0b08c1d7a`, stacked on Server PR #192 at `d3d0e4510a9c0d06ae71681de00880dcc922bdae`, which is stacked on PR #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`. Agent PR #87 (`feat/nats-only-transport-retirement-20261219`) is open/draft at `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e`. All are unmerged.

**Implementation:** Server PR #194 retires the dedicated Agent mTLS listener, Agent HTTP device routes and unused bearer authenticator; browser/admin/Setup HTTPS remains. Its Debian systemd pre-start migration removes only validated legacy Agent HTTP/mTLS config and identity slots. Agent PR #87 removes ServerURL/API configuration and production HTTP clients/requests; a repository-wide production Go-source guard rejects HTTP transport and legacy endpoint symbols. Agent management stays authenticated NATS WSS/TLS TCP 443 only. Agents remain SSH-free.

**Exact-head hosted evidence:**
- Server PR Go/security validation [#50505719008](https://github.com/gitarman94/Euryphos/actions/runs/50505719008) passed all 11 jobs on Server source head `6775c2e`, including tests/vet, supply-chain, installer lock prerequisites for Debian/RHEL/Rocky/Alma families, Debian 13/systemd-container first install/readiness, Setup-over-hybrid/composite-SSH, injected SSH loss/read-only recovery, ML-DSA browser trust qualification, and OpenSSH 10.6p1 hybrid/composite interoperability.
- Paired pinned live-NATS Agent/certificate lifecycle [#50505718971](https://github.com/gitarman94/Euryphos/actions/runs/50505718971) passed. Agent PR #87 exact-head Go [#50505021828](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505021828) and push [#50505016676](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505016676) passed.
- Server PR #194 also generated current unsigned Setup artifact [17316474131](https://github.com/gitarman94/Euryphos/actions/runs/50505719008/artifacts/17316474131), pinned to the exact `6775c2e` source revision; details are below.
- Agent PR #86 source/test head `2b2f849079adfd702b3ca8934202bf7bb93cce40` passed Agent validation and Windows process-tree jobs in push run [#50566810459](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50566810459). The supply-chain job failed: the candidate `go-licenses/v2@v2.0.1` scanner cannot cover 22 modules in the complete Go module graph, and the authoritative DEC-086 gate still reports denied/unlicensed dependencies (47 product packages: 17 denied, 30 allowed, 16 unlicensed; Syft scanner graph: 11 denied/286 allowed; Grant scanner graph: 11 denied/257 allowed; govulncheck graph: 6/6 allowed). The 11 scanner-tool denials are ten MPL-2.0 modules and `howett.net/plist@v1.0.1` (BSD-2-Clause-Views). The isolated-cache cleanup fix emitted no cleanup permission errors. Reports are retained at [artifact 17341388312](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50566810459/artifacts/17341388312), SHA-256 `caeb5a7e008a4f58a41fb5014429792528b2ed83206e0fc38f7e05c4ae19870b`. Documentation-only Agent head `e16300502e230e5c5fbccac89d786ec492dd1726` has new exact-head push/PR runs in progress; do not attribute the source-head pass to that docs head before its runs complete. Keep DEC-086 unchanged.

**Still open:** independent maintainer review in order #190, #192, then paired #194/#87; independent approval of the installer operator runbook; owner-workstation browser trust import/removal, fingerprint verification and Setup restart/reconnect; full-system Debian 13/systemd VM or bare-metal acceptance with SELinux Enforcing, actual reboot and recovery under #22; external Agent enrollment under #53 only after #22; and explicit owner decision/tests for CRL freshness and established-session behavior under #107. Hosted CI/systemd containers do not satisfy owner-workstation or full-system qualification. Keep #173 open and do not merge the stacked PRs out of order.

**Next dependency-ready work:** preserve the completed diagnostic scanner no-go and unchanged Syft/Grant gate; continue the Server stack in dependency order with independent review of #190 followed by #192. Do not claim review, owner approval or host acceptance based on CI.

## Current dependency state

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- Server PR #190 (`pqc-gate0-implementation`): open/draft at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. Exact-head PR Go [#50203390104](https://github.com/gitarman94/Euryphos/actions/runs/50203390104), push Go [#50203381626](https://github.com/gitarman94/Euryphos/actions/runs/50203381626) and paired NATS [#50203390218](https://github.com/gitarman94/Euryphos/actions/runs/50203390218) passed. Independent maintainer review is pending.
- Server PR #192 (`p0a-installer-serialization`): open/draft at `d3d0e4510a9c0d06ae71681de00880dcc922bdae`, based on exact PR #190 head `9e8b94a`. Exact-head PR Go [#50481856150](https://github.com/gitarman94/Euryphos/actions/runs/50481856150) and paired NATS [#50481856315](https://github.com/gitarman94/Euryphos/actions/runs/50481856315) passed. The latest fully validated implementation checkpoint `25c82f061347655bda3810f18e0adc7331d200d7` passed push/PR Go and privileged Debian 13/systemd-container installer qualification. Its artifact is superseded as a current test candidate by the newer #194 candidate below.
- Server PR #194 (`feat/nats-only-server-transport-20261219`): open/draft at `6775c2e60a1c3365956059a3b42aa0f0b08c1d7a`, based on #192 at `d3d0e451`. Exact-head Server PR Go/security/installer validation [#50505719008](https://github.com/gitarman94/Euryphos/actions/runs/50505719008) and paired live-NATS lifecycle [#50505718971](https://github.com/gitarman94/Euryphos/actions/runs/50505718971) passed. No independent review is recorded.
- Agent PR #87 (`feat/nats-only-transport-retirement-20261219`): open/draft at `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e`; its own PR Go and push runs [#50505021828](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505021828) and [#50505016676](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505016676) passed. Its paired NATS lifecycle was exercised from Server PR #194.
- Agent PR #86 (`fix/sbom-license-scan-20261215`): open/draft at docs head `e16300502e230e5c5fbccac89d786ec492dd1726`, whose exact-head push [#50567030672](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50567030672) and PR [#50567034175](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50567034175) were still running at this snapshot. Its source/test head `2b2f849` passed validate and Windows process-tree; supply-chain remains failed for the reasons above. Do not add license exceptions or ignores without explicit owner disposition.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, real services/accounts/protected files, activation/failure/rollback/interruption and actual reboot/recovery. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22.
- Server issue [#107](https://github.com/gitarman94/Euryphos/issues/107) remains open for owner-approved CRL freshness and established-session policy; do not invent a maximum age or revocation-session response.

## Runnable Setup test candidate

Current unsigned CI test candidate: [artifact 17316474131](https://github.com/gitarman94/Euryphos/actions/runs/50505719008/artifacts/17316474131), produced by exact-head Server PR validation [#50505719008](https://github.com/gitarman94/Euryphos/actions/runs/50505719008).

- Artifact name: `euryphos-setup-test-candidate.zip`; GitHub artifact size 25,563,662 bytes; artifact ZIP SHA-256 `e24e794f0abb0ef358a698c7c6ef27ad07156e373250c479388c4594151b3a2a`.
- Exact embedded Setup source/installer and Go VCS revision: `6775c2e60a1c3365956059a3b42aa0f0b08c1d7a`; build metadata reports `vcs.modified=false`. Build used Go 1.27.5.
- The bundle contains Linux amd64, Windows amd64 and macOS arm64 Setup binaries plus its metadata/checksum files. CI generated the embedded `SHA256SUMS`, verified all three binary hashes, checked executable formats, and ran Linux `-h` successfully. Linux is native CI-built; Windows and macOS are cross-compiled only and are not native-runtime qualified.
- Status in the embedded manifest: TEST CANDIDATE ONLY — NOT A SIGNED RELEASE OR PRODUCTION-APPROVED BUILD.

This artifact is source-pinned and integrity-checked for evaluation, but it does not authorize installation or substitute for operator-runbook approval, independent review, owner-workstation trust validation or full-system Debian 13/systemd/SELinux host acceptance. The runbook remains DRAFT. Do not use an earlier candidate pinned to `c51817b` when evaluating the current PR #194 source.

## Architecture constraints to retain

- Current selectable deployment is Master + local SQLite + mandatory co-located NATS. Do not expose remote database/broker, multiple NATS, multi-Master or HA choices yet.
- Agent management is outbound per-device NATS WSS/TLS TCP 443. No Agent HTTPS fallback. Agents never use SSH.
- SSH is only workstation Setup → Server infrastructure installation/maintenance. Require hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; reject classical-only negotiation.
- Require TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private links. No downgrade or unapproved MITM/termination.
- TCP4 preferred; NATS WSS on dedicated ingress IPv4/TCP 443. Master and NATS share port 443 only on distinct local IPs.
- Private keys stay on destination hosts. No live CA/device/NKEY/JWT/XKey identity migration without explicit interoperability and rollback evidence.
- Agent Linux service runs as root and Windows service as SYSTEM; Agent operational data is encrypted locally.
- Do not execute Policy snapshots until the owner approves language, triggers, execution identity, conflicts, signing and rollback semantics.
- No unsupported production, FIPS, NIST, FedRAMP, CNSA 2.0 or million-endpoint capacity claim.

## Where to continue

- [AGENTS.md](../AGENTS.md): mandatory session continuity and delivery rules.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): pending actions only, ordered by dependency.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): workstation/host procedure; DRAFT pending independent approval.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact algorithm/trust policy.
- Issues #22, #53, #107, #108, #171, #173, #182 and #183 contain their owning acceptance criteria.

At the end of each increment, verify live GitHub state, remove completed tasks from the backlog, update the owning issue/PR with evidence, and leave this handoff with one precise next action.