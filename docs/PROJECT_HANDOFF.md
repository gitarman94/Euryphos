# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-20  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## Current dependency state

- Server main remains `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 (`pqc-gate0-implementation`) remains open/draft at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. It has no independent submitted review and no reviewer requested.
- PR #192 (`p0a-installer-serialization`) remains open/draft, stacked on #190 at that exact base head. Its last installer application/source-and-test head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae`; subsequent continuation updates to the PR branch are documentation-only. Exact source/test head Go push [#50481852832](https://github.com/gitarman94/Euryphos/actions/runs/50481852832), PR Go [#50481856150](https://github.com/gitarman94/Euryphos/actions/runs/50481856150), and paired live Agent/NATS lifecycle [#50481856315](https://github.com/gitarman94/Euryphos/actions/runs/50481856315) passed. The hosted Debian 13/systemd/Setup-over-hybrid-SSH/SSH-loss recovery evidence remains container qualification only.
- The current PR #192 branch has no independent submitted review and no reviewer requested. `docs/INSTALLER_OPERATOR_RUNBOOK.md` remains DRAFT and unapproved.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, actual service identities/protected files, real listener behavior and reboot/recovery. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22. Owner-workstation trust import/removal, fingerprint verification and Setup restart/reconnect are also pending.
- Agent main is `6a58339d77331c57901fc136202d8a5110735354`. Server's paired NATS workflow pin remains `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec`; the intervening Agent main changes remain documentation-only, so the pinned runtime is source-equivalent. Agent PR #86 remains open/draft; its source/test head `3478556eec382e9722ab0dccf3e2f8979a485291` has exact-head run [#50646176156](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50646176156): Agent validation and Windows process-tree checks passed, but strict DEC-086 scanner-tool license validation failed. The product dependency graph is 29/29 allowed, govulncheck is 6/6 allowed, and Syft/Grant scanner graphs retain the same 11 denied tool dependencies. The candidate go-licenses scan fails closed on 22 uncovered module paths. The CI-only output-isolation correction prevents candidate scanner binaries contaminating the Agent product SBOM; no Agent runtime/identity/transport/installer/SSH behavior or license policy changed.
- Do not begin Agent enrollment, PQC Gate 0 or Gate 1 ahead of the P0-A review, runbook, workstation and #22 acceptance dependencies. NATS-only cleanup PRs #194/#87 remain downstream work, not a reason to skip the current gate.

## Runnable Setup test candidate

Current exact-source Setup test candidate: GitHub Actions artifact [17307855553](https://github.com/gitarman94/Euryphos/actions/runs/50481856150/artifacts/17307855553), produced by successful PR validation [#50481856150](https://github.com/gitarman94/Euryphos/actions/runs/50481856150).

- Archive size: 25,587,124 bytes. Archive SHA-256 (also matching the GitHub Actions artifact digest): `5660ca146f2a2d6a588a40800de5f0cff1ab717efbf89b2ddbdc50a409c59aff`.
- Embedded source/installer commit and Go VCS revision: `d3d0e4510a9c0d06ae71681de00880dcc922bdae`. BUILD-INFO records workflow event commit `654af9fd72528a0777ec218832ebe5f992c9b20d`, a clean build tree and `TEST CANDIDATE ONLY`.
- The archive's `SHA256SUMS` file was independently verified. Linux amd64: `d11a174f2531c5bb47a472f36a1d4b2200a4243c61f7f6e96594ef3f0a60d637`; Windows amd64: `de73a173e92043df5c04824e83e26e1934a702b7977a18e5b0f37cba82bb02c9`; macOS arm64: `8f8bf9fbd92a5fa0bd3210da7ced2ce08313aa875a8fe4e32629c723d40b50d5`.
- File inspection confirms ELF x86-64, PE32+ x86-64 and Mach-O arm64. Linux amd64 is a native CI build and `-h` exits successfully. Windows amd64 and macOS arm64 are cross-compiled only; neither has native runtime qualification.
- Exact-source Server Go push [#50481852832](https://github.com/gitarman94/Euryphos/actions/runs/50481852832), PR [#50481856150](https://github.com/gitarman94/Euryphos/actions/runs/50481856150), and paired live NATS lifecycle [#50481856315](https://github.com/gitarman94/Euryphos/actions/runs/50481856315) passed. Hosted tests cover installer validation/locking, Debian 13/systemd container install/readiness, Setup-over-hybrid/composite SSH, injected SSH loss and exact-host reconnect/read-only recovery.
- The build is an unsigned disposable test candidate only. It is not a signed release, production approval, owner-workstation acceptance or full-system Debian 13/SELinux-Enforcing/reboot acceptance.

## Next action

Obtain an independent Server maintainer review of #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, then review the full current #192 diff against that exact base. The last installer application/source-and-test head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae`; the later continuation commits on the PR branch update documentation only. No independent review is recorded and no reviewer is requested. Do not self-approve or equate hosted CI with review.

After review, follow the backlog in order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53. Container CI clears none of the owner-workstation/full-system gates. Keep Gate 0 and Gate 1 blocked until their stated dependencies pass.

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