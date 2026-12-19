# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-19  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## Current dependency state

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 (`pqc-gate0-implementation`): open/draft at exact head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on current main. Exact-head push Go [#50203381626](https://github.com/gitarman94/Euryphos/actions/runs/50203381626), PR Go [#50203390104](https://github.com/gitarman94/Euryphos/actions/runs/50203390104), and paired live Agent/NATS lifecycle [#50203390218](https://github.com/gitarman94/Euryphos/actions/runs/50203390218) completed successfully.
- PR #192 (`p0a-installer-serialization`) remains open/draft, based directly on the current #190 head above. Its last validated application source/test SHA is `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`: exact-head push Go [#50203624626](https://github.com/gitarman94/Euryphos/actions/runs/50203624626) and PR Go [#50203632139](https://github.com/gitarman94/Euryphos/actions/runs/50203632139) each passed all 11 jobs; paired live Agent/NATS lifecycle [#50203632100](https://github.com/gitarman94/Euryphos/actions/runs/50203632100) passed. This includes the seven-image installer lock matrix, Debian 13/systemd-container installer transaction, Setup-over-hybrid-SSH, SSH-loss/recovery, supply-chain and OpenSSH hybrid/composite interoperability. Documentation-only successors changed only the three `docs/` files; at the last live check the branch head was `51dc3c3b1ac48212ae1d0813e8cc20d4feade716`. Its push run [#50473506807](https://github.com/gitarman94/Euryphos/actions/runs/50473506807) was active, PR Go [#50473512676](https://github.com/gitarman94/Euryphos/actions/runs/50473512676) was queued, and paired live NATS [#50473512624](https://github.com/gitarman94/Euryphos/actions/runs/50473512624) was active. The current handoff refresh is also documentation-only; verify the live PR head/workflows before relying on this in-progress revalidation.
- Neither PR has an independent maintainer review. Both remain draft/open; green automated checks do not approve the PRs or the operator runbook.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for a full Debian 13/systemd VM or bare-metal host with SELinux Enforcing and an actual reboot/recovery. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22.
- Agent main is `85d62384a7e7c5d45b1cef7b16937199c82d4690`. The Server paired lifecycle workflow is pinned to Agent `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec`; comparison shows six commits ahead and zero behind, all six documentation-only, so the tested Agent runtime source is unchanged. Agent PR #86 remains open/draft with its scanner-tool license gate failing closed; see the Agent handoff.

## Runnable Setup test candidate

A new source-pinned Setup candidate was built from the current exact PR #192 head:
- GitHub artifact: [euryphos-setup-test-candidate, artifact 17185713088](https://github.com/gitarman94/Euryphos/actions/runs/50203632139/artifacts/17185713088), from PR workflow [#50203632139](https://github.com/gitarman94/Euryphos/actions/runs/50203632139).
- The earlier candidate from the prior development chat (source `2d4648ab`) is preserved separately as [artifact 17305391537](https://github.com/gitarman94/Euryphos/actions/runs/50476974214/artifacts/17305391537), with 90-day retention. Both candidates and their checksums are indexed in [SETUP_TEST_CANDIDATE_ARCHIVE.md](SETUP_TEST_CANDIDATE_ARCHIVE.md).
- Archive SHA-256: `36f877fcce3e85483c7b562b42e1cfb8415ffa32642cc660b85169485225637f` (matches the GitHub artifact digest).
- Contents: Linux amd64, Windows amd64, macOS arm64, BUILD-INFO.txt and SHA256SUMS.
- Embedded source SHA: `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`, matching the exact PR head. Internal SHA256SUMS checks passed; ELF/Mach-O/PE file types were verified; Linux `-h` passed.
- Linux is a native amd64 build and dynamically links glibc. Windows amd64 and macOS arm64 are cross-compiled only and are not native runtime qualifications.

This is an unsigned test candidate, not a signed release, not a production-approved build, and not evidence of owner-workstation or target-host acceptance. Do not run it against production hosts.

The PR workflow pins the source commit into Setup with `-X main.setupInstallerSourceCommit=<SHA>`; the target plan and installer source are pinned rather than fetched from moving main. The tagged-release workflow builds Setup binaries for Linux/Windows/macOS, checksums them and verifies provenance before publication.

## Next action

Obtain an independent Server maintainer review of PR #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, followed by PR #192 at `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. Exact-head Go and live-NATS validation now pass; no independent reviewer is assigned or recorded. Do not self-approve or treat CI as review.

Then follow the backlog order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53. No owner-workstation or full-system host gate is cleared by container CI.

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