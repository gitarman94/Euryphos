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
- PR #190 (`pqc-gate0-implementation`): open/draft at head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. Exact-head Go push [#50203381626](https://github.com/gitarman94/Euryphos/actions/runs/50203381626), PR [#50203390104](https://github.com/gitarman94/Euryphos/actions/runs/50203390104), paired NATS [#50203390218](https://github.com/gitarman94/Euryphos/actions/runs/50203390218) passed. Independent maintainer review remains pending.
- PR #192 (`p0a-installer-serialization`): open/draft, stacked on #190 at its exact base head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`. The last fully validated code/workflow head is `ae0ff37d6ab69edb595e6df4f31f89da5ff1dc3e`; its functional application/source-and-test change remains `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. Subsequent commits are documentation-only continuity/runbook synchronization; use the live PR head shown by GitHub as the reviewer target, and require its exact-head workflows to pass.
- Exact-head PR validation [#50479757529](https://github.com/gitarman94/Euryphos/actions/runs/50479757529) and push validation [#50479753353](https://github.com/gitarman94/Euryphos/actions/runs/50479753353) both completed successfully on `ae0ff37d6ab69edb595e6df4f31f89da5ff1dc3e`, with all 11 jobs green. This includes Go tests/vet, supply-chain/SBOM/license/vulnerability checks, hybrid/composite OpenSSH interoperability, all seven installer-lock image checks, clean-source Setup build provenance, ML-DSA TLS/Chromium trust, Debian 13/systemd first-install/readiness, Setup-over-hybrid-SSH and injected SSH-loss/exact-host reconnect/read-only recovery. Paired pinned-Agent/NATS integration [#50479757508](https://github.com/gitarman94/Euryphos/actions/runs/50479757508) also passed on the same Server head.
- Retained exact-head artifacts from PR run #50479757529 include the Setup test candidate [17306164907](https://github.com/gitarman94/Euryphos/actions/runs/50479757529/artifacts/17306164907), direct Debian 13 installer evidence [17307145164](https://github.com/gitarman94/Euryphos/actions/runs/50479757529/artifacts/17307145164), Setup-over-SSH [17305694980](https://github.com/gitarman94/Euryphos/actions/runs/50479757529/artifacts/17305694980), and SSH-loss/recovery [17306616686](https://github.com/gitarman94/Euryphos/actions/runs/50479757529/artifacts/17306616686). The Setup candidate is unsigned/test-only; it is pinned to the exact clean source head and CI validates the per-platform VCS revision and `vcs.modified=false`.
- Neither Server PR has independent maintainer review. Both remain draft/open; CI is not reviewer approval or runbook authorization.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, actual service identities/protected files, failure/rollback/interruption and real reboot/recovery. Hosted container CI is not a substitute. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22.
- Agent main is `85d62384a7e7c5d45b1cef7b16937199c82d4690`. Server's paired lifecycle workflow pin `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec` is an ancestor of Agent main (main is six commits ahead, zero behind); the complete delta contains only `docs/PROJECT_HANDOFF.md`, so the pinned Agent runtime remains code-equivalent to current main. Agent PR #86 remains open/draft; its latest supply-chain run [#50479757089](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50479757089) fails closed on 11 scanner-tool license denials under unchanged DEC-086 (10 MPL-2.0 and `howett.net/plist@v1.0.1`, BSD-2-Clause-Views). Go/tests, builds, NATS integration and Windows process-tree checks pass. Do not add license exceptions or ignores without owner disposition.

## Runnable Setup test candidate

Current clean-source Setup test candidate: GitHub Actions artifact [17306164907](https://github.com/gitarman94/Euryphos/actions/runs/50479757529/artifacts/17306164907), produced by exact-head PR validation [#50479757529](https://github.com/gitarman94/Euryphos/actions/runs/50479757529).

- Embedded source/installer pin and Go VCS revision: `ae0ff37d6ab69edb595e6df4f31f89da5ff1dc3e`. The workflow compares the PR source tree with the workflow-event tree, builds from an independent clean clone and requires exact `vcs.revision` plus `vcs.modified=false` for Linux, Windows and macOS.
- Go 1.27.5; Linux amd64 native CI build; Windows amd64 and macOS arm64 cross-compiled only, not native runtime-qualified. The validation job checks internal candidate checksums, platform file types, Linux `-h`, ML-DSA TLS/Chromium trust lifecycle and clean-source metadata.
- Exact-head PR and push validation [#50479757529](https://github.com/gitarman94/Euryphos/actions/runs/50479757529) / [#50479753353](https://github.com/gitarman94/Euryphos/actions/runs/50479753353) and paired live NATS [#50479757508](https://github.com/gitarman94/Euryphos/actions/runs/50479757508) passed. The hosted Debian 13/systemd integration covers direct install/readiness, Setup-over-hybrid/composite SSH, and induced SSH-loss with exact-host reconnect/read-only recovery.

Unsigned disposable test candidate only, not signed release, production approval, owner-workstation acceptance or full-system host acceptance. Its application code is functionally the `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732` source/test increment; `0132e92` adds CI/workflow-only commits. Prior-chat candidate remains preserved separately as artifacts [17305826144](https://github.com/gitarman94/Euryphos/actions/runs/50477020248/artifacts/17305826144) and [17305391537](https://github.com/gitarman94/Euryphos/actions/runs/50476974214/artifacts/17305391537). Their original bytes/checksums remain unchanged, but older candidate Go metadata reports `vcs.modified=true`; see the candidate archive register.

## Next action

Obtain an independent Server maintainer review of #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, then #192 at the live branch head shown by GitHub. The last fully validated code/workflow checkpoint is `ae0ff37d6ab69edb595e6df4f31f89da5ff1dc3e`; the last functional source/test change is `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. Review #190 first, then the entire #192 diff including installer/PKI/recovery and CI provenance. Green CI is not independent review.

After review, follow the backlog in order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53. Container CI clears none of the owner-workstation/full-system gates.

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