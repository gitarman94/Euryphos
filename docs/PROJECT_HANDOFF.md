# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-19  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## NATS-only Agent transport workstream — issue #173

Paired PRs remain open/unmerged: Server [#194](https://github.com/gitarman94/Euryphos/pull/194), tested source-code head `841cf5137c76fc8c0684c2b608b3ed42b60a3d39`; Agent [#87](https://github.com/gitarman94/Euryphos-Agent/pull/87), tested source-code head `0b583271e84c4253f93f3f0c80373fa1a54cefe3`. Agent's latest PR head is `409dfb76a754d4d0c273137058e3e5aec3bb2756` after a documentation-only README/handoff update. The Server workflow pin has been advanced to that exact current Agent PR head; repeat the paired live-NATS run after this docs-only change.

- Server removes the Agent mTLS listener and Agent HTTP data/control routes, unused device-bearer HTTP authenticator and old listener TLS identity loader. Browser/Admin/Setup HTTPS and administrator certificate-status GET remain.
- Agent removes Server URL/API URL settings, general HTTP request/client code, dedicated device-mTLS HTTP client and old HTTP transport tests. Installer rejects retired URL flags/environment settings; upgrade/repair strips retired JSON keys while preserving the device identity.
- Setup activation/recovery routes, old provisioning UI/helper and Agent internal-service certificate purposes are retired. Agent endpoint certificates remain `PurposeEndpointDevice`; Master/NATS service identities remain.
- systemd runs `retire-legacy-agent-config --pre-start` to remove stale legacy Agent env keys, activation journal and the two validated old PKI identity slots/files. The old recovery CLI name is a cleanup compatibility alias only. ProtectedStore no longer creates/requires those slots.
- NATS rotation proof remains an in-memory certificate adapter invoked from authenticated NATS control messages; there is no Agent HTTP listener or fallback.

**Hosted validation passed on tested code heads:** Server Go tests/vet, Linux release packaging, Server/PKI builds, protected-NATS static security checks, HTTP enrollment boundary, workstation Setup build/cross-build and ML-DSA TLS/Chromium trust (Server run [#50494532751](https://github.com/gitarman94/Euryphos/actions/runs/50494532751)); Agent PR/push Go validation ([#50494507926](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50494507926), [#50494505956](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50494505956)); paired live-NATS integration [#50494532671](https://github.com/gitarman94/Euryphos/actions/runs/50494532671); Debian 13/systemd first-install and legacy-state migration, Setup-over-hybrid/composite-SSH, injected SSH loss/read-only recovery, OpenSSH hybrid/PQC, supply-chain/SBOM and all seven installer prerequisite images.

**Remaining:** Re-run paired NATS on the new Agent documentation head; independent maintainer review; full-system Debian 13/systemd/SELinux VM/bare-metal and owner-workstation trust import/removal/Setup restart-reconnect qualification; external enrollment and remaining complete package/config/source compatibility review. Full-system gates remain under #22/#53; CRL max-age and established-session behavior remain owner decisions under #107.


## Current dependency state

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 (`pqc-gate0-implementation`): open/draft at head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. Exact-head Go push [#50203381626](https://github.com/gitarman94/Euryphos/actions/runs/50203381626), PR [#50203390104](https://github.com/gitarman94/Euryphos/actions/runs/50203390104), paired NATS [#50203390218](https://github.com/gitarman94/Euryphos/actions/runs/50203390218) passed. Independent maintainer review remains pending.
- PR #192 (`p0a-installer-serialization`): open/draft, stacked on #190 at its exact base head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`. The latest fully validated PR branch head is `25c82f061347655bda3810f18e0adc7331d200d7`; the last functional application/source-and-test change remains `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. Commits after the functional change are CI/workflow and documentation-only.
- Exact-head push Go validation [#50480868400](https://github.com/gitarman94/Euryphos/actions/runs/50480868400) and PR Go validation [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597) both passed all 11 jobs on `25c82f0`. Paired live Agent/NATS integration [#50480872562](https://github.com/gitarman94/Euryphos/actions/runs/50480872562) also passed. Coverage includes Go tests/vet, supply-chain/SBOM/license/vulnerability checks, hybrid/composite OpenSSH, seven installer-lock images, clean-source Setup provenance, ML-DSA TLS/Chromium trust, Debian 13/systemd first-install/readiness, Setup-over-hybrid-SSH and injected SSH-loss/exact-host reconnect/read-only recovery. This remains hosted Debian 13/systemd-container evidence, not full-system VM/bare-metal or owner-workstation qualification.
- Retained PR #192 artifacts from run #50480872597: exact-head clean-source Setup test candidate [17307306960](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307306960), direct Debian installer [17306444924](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17306444924), Setup-over-hybrid-SSH [17307257299](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307257299), SSH-loss recovery [17307540296](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307540296), and supply-chain [17307350660](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307350660). The Setup artifact is unsigned/test-only, source-pinned to `25c82f0`, and its embedded Go VCS revision plus `vcs.modified=false` were independently checked.
- Neither Server PR has independent maintainer review. Both remain draft/open; CI is not reviewer approval or runbook authorization.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, actual service identities/protected files, failure/rollback/interruption and real reboot/recovery. Hosted container CI is not a substitute. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22.
- Agent main is `6a58339d77331c57901fc136202d8a5110735354`. Server's paired lifecycle workflow pin `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec` is eight commits behind / zero ahead; the complete delta changes only `docs/PROJECT_HANDOFF.md`, so the pinned Agent runtime remains code-equivalent to current main. Agent PR #86 is open/draft at documentation-synchronized head `2a2dc56cf3f559adfa4228a1b610ddd5a246bffb`; its handoff conflict is resolved and GitHub now reports it mergeable/clean. Exact-head PR/push CI is running on that documentation-only head. The last scanner source/test run [#50479757089](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50479757089) fails closed on 11 scanner-tool license denials under unchanged DEC-086 (10 MPL-2.0 and `howett.net/plist@v1.0.1`, BSD-2-Clause-Views); project deps 29/29 and govulncheck 6/6 pass. Do not add license exceptions or ignores without owner disposition.

## Runnable Setup test candidate

Current clean-source Setup test candidate: GitHub Actions artifact [17307306960](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307306960), produced by exact-head PR validation [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597).

- Archive SHA-256: `322b7acdf56ea15764121e5e3791dce0a2761b4965e04983eb906adf3e716485`.
- Internal `SHA256SUMS` SHA-256: `438f56957177f9149f987199b25ab50eaa7a0e27b15dbdbafc17270beb51a0b2`.
- Embedded source/installer commit and Go VCS revision: `25c82f061347655bda3810f18e0adc7331d200d7`. `BUILD-INFO.txt` confirms the exact source revision, clean build tree, and event-tree verification. All three platforms report `vcs.modified=false`.
- Binary SHA-256 values independently verified against `SHA256SUMS`: Linux amd64 `2f06cb74b62b87b0374dbb01ad260b2214880bdc8d3585c963e293fd34865c84`; Windows amd64 `781fc71ba57ea766e44173de4fffed00a093081ceace221bb3bdfe5dd510f81c`; macOS arm64 `afdcf763c27cdfd57ff3e8255bfc9fed8070ba5889a3fef70ea93ec23a8a0c1c`.
- File inspection confirms ELF x86-64, PE32+ x86-64 and Mach-O arm64. Linux `-h` exits successfully. Go 1.27.5.
- Linux amd64 is a native CI build; Windows amd64 and macOS arm64 are cross-compiled only, not native runtime-qualified. ML-DSA TLS/Chromium trust lifecycle passed.
- Exact-head PR [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597), push [#50480868400](https://github.com/gitarman94/Euryphos/actions/runs/50480868400) and paired live NATS [#50480872562](https://github.com/gitarman94/Euryphos/actions/runs/50480872562) all passed. Hosted Debian 13/systemd direct install/readiness, Setup-over-hybrid/composite SSH, and induced SSH-loss/exact-host reconnect/read-only recovery passed.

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