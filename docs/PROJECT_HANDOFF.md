# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-19  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## NATS-only Agent transport workstream — issue #173

The paired Server/Agent implementation remains **open/draft/unmerged**. Server PR #194 is stacked on Server PR #192; Agent PR #87 is the paired Agent-side removal. Current Server source/test head: `c51817bc279f4f504b1de6be837cb04c2fea3e91`. Agent source/test baseline: `8f0bd4d7606e42f23ec4226898371f329b5d9fbe`; current Agent branch head `c674452706ab7c63eedb47390997304c9364121b` adds documentation only. The Server paired integration workflow is updated below to pin that exact Agent head. Verify live PR refs and CI before every continuation.

**Boundary and migration**
- Server removes the Agent mTLS listener, Agent HTTP device/control routes and obsolete listener activation paths. Browser/Admin/Setup HTTPS remains, including the admin-protected certificate-status endpoint.
- Agent removes ServerURL/AgentAPIURL and the production HTTP request/client and device-mTLS paths. Enrollment, control and data traffic use authenticated NATS; there is no HTTPS fallback. Endpoint-device certificate identity and Server DB/CRL authorization remain.
- Existing Server installations run root-only `retire-legacy-agent-config --pre-start` through systemd. The migration removes only retired environment settings, the activation journal and two allowlisted legacy Agent PKI slots after validating type, ownership, mode, names and symlinks. A security review found `FileMode.Perm()` omits setuid/setgid/sticky bits; Server head `c51817b` adds explicit rejection of all three on the journal, directories and files, with regression coverage.
- Debian 13/systemd integration seeds legacy state, restarts the installed service via ExecStartPre, verifies removal while retaining Master HTTPS and NATS identity, performs first-install/readiness, Setup-over-hybrid/composite-SSH and injected SSH-loss/exact-host read-only recovery. This is a privileged disposable systemd container, not full-system host qualification.

**Exact-head hosted validation — 2026-12-19**
- Server PR validation [#50503669983](https://github.com/gitarman94/Euryphos/actions/runs/50503669983), push validation [#50503666371](https://github.com/gitarman94/Euryphos/actions/runs/50503666371) and paired live-NATS Agent/certificate lifecycle [#50503669858](https://github.com/gitarman94/Euryphos/actions/runs/50503669858) passed on Server source/test head `c51817b`. The PR/push runs include Go tests/vet/build/package, transport/provenance/security checks, supply-chain, hybrid/composite OpenSSH, distro prerequisites and Debian 13/systemd install/Setup/SSH-loss recovery.
- The paired NATS run checked out Agent commit `29f1ad84c71615c0e16c53211afe546ff7cb4588` at the time and passed real Agent-binary NATS bootstrap and certificate-rotation request/reply. This branch update pins Agent head `c674452706ab7c63eedb47390997304c9364121b`; its new exact-head paired run must pass before treating that updated pin as qualified.
- Agent PR [#50504539931](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50504539931) and push [#50504536018](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50504536018) passed on docs-only head `c674452`. Agent runtime/installer source was not changed after source/test head `8f0bd4d`.

**Remaining gates**
Independent Server maintainer review remains required in order: #190, then #192, then paired #194/#87. The installer operator runbook remains DRAFT and needs independent approval. Owner-workstation trust import/removal, fingerprint verification and Setup restart/reconnect remain unqualified. Full Debian 13/systemd VM or bare-metal acceptance with SELinux Enforcing and actual reboot/recovery remains open under #22; hosted containers do not satisfy it. External Agent WSS enrollment #53 follows #22. CRL max-age and established-session behavior remain owner decisions under #107. Keep #173 and both paired PRs open/draft/unmerged until all applicable review and acceptance evidence is recorded.


## Current dependency state

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 (`pqc-gate0-implementation`): open/draft at head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. Exact-head Go push [#50203381626](https://github.com/gitarman94/Euryphos/actions/runs/50203381626), PR [#50203390104](https://github.com/gitarman94/Euryphos/actions/runs/50203390104), paired NATS [#50203390218](https://github.com/gitarman94/Euryphos/actions/runs/50203390218) passed. Independent maintainer review remains pending.
- PR #192 (`p0a-installer-serialization`): open/draft, stacked on #190 at its exact base head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`. The live PR #192 head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae`; it is documentation-only relative to the last functional application/source-and-test change `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. The fully validated exact-head checkpoint `25c82f061347655bda3810f18e0adc7331d200d7` remains an earlier source/test increment, not the live head.
- Exact-head push Go validation [#50480868400](https://github.com/gitarman94/Euryphos/actions/runs/50480868400) and PR Go validation [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597) both passed all 11 jobs on `25c82f0`. Paired live Agent/NATS integration [#50480872562](https://github.com/gitarman94/Euryphos/actions/runs/50480872562) also passed. Coverage includes Go tests/vet, supply-chain/SBOM/license/vulnerability checks, hybrid/composite OpenSSH, seven installer-lock images, clean-source Setup provenance, ML-DSA TLS/Chromium trust, Debian 13/systemd first-install/readiness, Setup-over-hybrid-SSH and injected SSH-loss/exact-host reconnect/read-only recovery. This remains hosted Debian 13/systemd-container evidence, not full-system VM/bare-metal or owner-workstation qualification.
- Retained PR #192 artifacts from run #50480872597: exact-head clean-source Setup test candidate [17307306960](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307306960), direct Debian installer [17306444924](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17306444924), Setup-over-hybrid-SSH [17307257299](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307257299), SSH-loss recovery [17307540296](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307540296), and supply-chain [17307350660](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307350660). The Setup artifact is unsigned/test-only, source-pinned to `25c82f0`, and its embedded Go VCS revision plus `vcs.modified=false` were independently checked.
- Neither Server PR has independent maintainer review. Both remain draft/open; CI is not reviewer approval or runbook authorization.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, actual service identities/protected files, failure/rollback/interruption and real reboot/recovery. Hosted container CI is not a substitute. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22.
- Agent main is `6a58339d77331c57901fc136202d8a5110735354`. Server's paired lifecycle workflow pin `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec` is eight commits behind / zero ahead; the complete delta changes only `docs/PROJECT_HANDOFF.md`, so the pinned Agent runtime remains code-equivalent to current main. Agent PR #86 is open/draft at documentation-synchronized head `2a2dc56cf3f559adfa4228a1b610ddd5a246bffb`; its handoff conflict is resolved and GitHub now reports it mergeable/clean. Exact-head PR/push CI is running on that documentation-only head. The last scanner source/test run [#50479757089](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50479757089) fails closed on 11 scanner-tool license denials under unchanged DEC-086 (10 MPL-2.0 and `howett.net/plist@v1.0.1`, BSD-2-Clause-Views); project deps 29/29 and govulncheck 6/6 pass. Do not add license exceptions or ignores without owner disposition.

## Runnable Setup test candidate

Current unsigned CI test candidate: [artifact 17315568913](https://github.com/gitarman94/Euryphos/actions/runs/50503669983/artifacts/17315568913), produced by exact-head PR validation [#50503669983](https://github.com/gitarman94/Euryphos/actions/runs/50503669983).

- Archive: `euryphos-setup-test-candidate.zip`; SHA-256 `8cd040c05fb535c4ee0f90b051dfee67f6e473cd24df586bfea487e562c60774`.
- Embedded source/installer and Go VCS revision: `c51817bc279f4f504b1de6be837cb04c2fea3e91`; workflow PR merge-tree commit: `cde3627a14a692118a49ddea472955b08e3e9491`. Build metadata reports a clean source tree.
- Internal `SHA256SUMS` file SHA-256: `89c1b32e34a64987ad90a0e28a4096f54ab4fa70f7c9365713699888ac5c8764`.
- Binary SHA-256: Linux amd64 `969421f15adc3200a41889fdf24eabdf6942548f0f4e3913d462518b25ac51ee`; Windows amd64 `e95f44a976665ff766fa24363206f04c1b53775706e6e3bff5ab6c2ba69566df`; macOS arm64 `b9e35c905a8a38a55e45f76ec6350a68ab28558755738cb81ac45ddec6f29f29`. All match the embedded checksum manifest.
- File inspection identifies ELF x86-64, PE32+ x86-64 and Mach-O arm64; Go 1.27.5. Linux is native CI-built; Windows and macOS are cross-compiled only and are not native runtime-qualified. Linux `-h` exits successfully.

This candidate is unsigned, test-only and not production-approved. It is not a signed release or proof of owner-workstation/full-system acceptance.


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